package runner

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// cursorAskPending 挂起的 Cursor ask_question / create_plan，等前端回传后再写 JSON-RPC result。
type cursorAskPending struct {
	AcpID  any
	Params map[string]any
	// Kind: "ask"（默认）| "plan"
	Kind string
	// Flat 已下发的 permission.request Data，切会话时原样重放，避免刷新后丢失 Build。
	Flat map[string]any
}

// normalizeCursorAskQuestion 把 Cursor ask_question 入参归一为宿主表单入参：
// questions[] 每项 {question, header, options[{label, id?, description?}], multiSelect}。
func normalizeCursorAskQuestion(params map[string]any) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	toolCallID, _ := params["toolCallId"].(string)
	title := strings.TrimSpace(stringValue(params["title"]))
	message := title
	if message == "" {
		message = "请回答以下问题"
	}
	header := title
	if header == "" {
		header = "问题"
	}
	questionsOut := []any{}
	if rawQuestions, ok := params["questions"].([]any); ok {
		for _, raw := range rawQuestions {
			q, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			prompt := strings.TrimSpace(stringValue(q["prompt"]))
			if prompt == "" {
				continue
			}
			optionsOut := []any{}
			if rawOpts, ok := q["options"].([]any); ok {
				for _, rawOpt := range rawOpts {
					opt, ok := rawOpt.(map[string]any)
					if !ok {
						continue
					}
					label := strings.TrimSpace(stringValue(opt["label"]))
					if label == "" {
						continue
					}
					item := map[string]any{"label": label}
					if id := strings.TrimSpace(stringValue(opt["id"])); id != "" {
						item["id"] = id
					}
					if desc := strings.TrimSpace(stringValue(opt["description"])); desc != "" {
						item["description"] = desc
					}
					optionsOut = append(optionsOut, item)
				}
			}
			if len(optionsOut) < 2 {
				continue
			}
			item := map[string]any{
				"question":    prompt,
				"header":      header,
				"options":     optionsOut,
				"multiSelect": q["allowMultiple"] == true,
			}
			questionsOut = append(questionsOut, item)
		}
	}
	return map[string]any{
		"requestId":  uuid.NewString(),
		"toolCallId": strings.TrimSpace(toolCallID),
		"input": map[string]any{
			"title":     message,
			"questions": questionsOut,
		},
	}
}

// buildCursorAskQuestionResult
// 业务逻辑：按官方 cursor/ask_question 回包形状组装 outcome；deny/取消走 cancelled。
func buildCursorAskQuestionResult(params map[string]any, behavior string, updatedInput any) map[string]any {
	if strings.TrimSpace(behavior) != "allow" {
		return map[string]any{
			"outcome": map[string]any{
				"outcome": "cancelled",
			},
		}
	}
	answersByPrompt := extractAskAnswersByPrompt(updatedInput)
	outAnswers := []any{}
	rawQuestions, _ := params["questions"].([]any)
	for _, raw := range rawQuestions {
		q, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		questionID := strings.TrimSpace(stringValue(q["id"]))
		prompt := strings.TrimSpace(stringValue(q["prompt"]))
		if questionID == "" || prompt == "" {
			continue
		}
		answerStr := strings.TrimSpace(answersByPrompt[prompt])
		if answerStr == "" {
			continue
		}
		labelToID := map[string]string{}
		if rawOpts, ok := q["options"].([]any); ok {
			for _, rawOpt := range rawOpts {
				opt, ok := rawOpt.(map[string]any)
				if !ok {
					continue
				}
				label := strings.TrimSpace(stringValue(opt["label"]))
				id := strings.TrimSpace(stringValue(opt["id"]))
				if label == "" {
					continue
				}
				if id == "" {
					id = label
				}
				labelToID[label] = id
				labelToID[id] = id
			}
		}
		selected := []string{}
		for _, part := range strings.Split(answerStr, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if id, ok := labelToID[part]; ok {
				selected = append(selected, id)
				continue
			}
			selected = append(selected, part)
		}
		if len(selected) == 0 {
			continue
		}
		outAnswers = append(outAnswers, map[string]any{
			"questionId":        questionID,
			"selectedOptionIds": selected,
		})
	}
	// allow 但无任何有效答案时不得回 answered+空数组，否则 Cursor 行为未定义。
	if len(outAnswers) == 0 {
		return map[string]any{
			"outcome": map[string]any{
				"outcome": "cancelled",
			},
		}
	}
	return map[string]any{
		"outcome": map[string]any{
			"outcome": "answered",
			"answers": outAnswers,
		},
	}
}

// extractAskAnswersByPrompt 从前端 updatedInput.answers（题干→选项文案）取出映射。
func extractAskAnswersByPrompt(updatedInput any) map[string]string {
	out := map[string]string{}
	root, ok := updatedInput.(map[string]any)
	if !ok || root == nil {
		return out
	}
	rawAnswers, ok := root["answers"]
	if !ok || rawAnswers == nil {
		return out
	}
	switch answers := rawAnswers.(type) {
	case map[string]any:
		for key, value := range answers {
			prompt := strings.TrimSpace(key)
			if prompt == "" {
				continue
			}
			out[prompt] = strings.TrimSpace(fmt.Sprint(value))
		}
	case map[string]string:
		for key, value := range answers {
			prompt := strings.TrimSpace(key)
			if prompt == "" {
				continue
			}
			out[prompt] = strings.TrimSpace(value)
		}
	}
	return out
}
