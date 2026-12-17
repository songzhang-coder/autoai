package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type webFetchTool struct{}

func (webFetchTool) Name() string { return "WebFetch" }
func (webFetchTool) Description() string {
	return "Fetch an http(s) URL and return a plain-text rendering of the response body, truncated to fit the context. " +
		"Use it for documentation, API references and release notes."
}
func (webFetchTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"url": map[string]any{"type": "string", "description": "Absolute http(s) URL to fetch"},
	}, []string{"url"})
}
func (webFetchTool) ConcurrencySafe() bool { return true }
func (webFetchTool) ReadOnly() bool        { return true }

func (webFetchTool) Call(ctx context.Context, input map[string]any, _ *Context) Result {
	rawURL := stringInput(input, "url")
	if rawURL == "" {
		return Result{Content: "url is required", IsError: true}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	req.Header.Set("User-Agent", "autoai-agentloop")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	text := stripTags(string(body))
	return Result{Content: truncateResult(fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, text))}
}

type notebookTool struct{}

func (notebookTool) Name() string { return "NotebookEdit" }
func (notebookTool) Description() string {
	return "Read or replace a cell of a Jupyter notebook (.ipynb) by cell number, leaving the rest of the notebook untouched."
}
func (notebookTool) InputSchema() map[string]any {
	return objectSchema(map[string]any{
		"notebook_path": map[string]any{"type": "string", "description": "Path to the .ipynb file"},
		"cell_number":   map[string]any{"type": "number", "description": "0-based cell index to read or replace"},
		"new_source":    map[string]any{"type": "string", "description": "New cell source; omit it to read the cell instead"},
		"cell_type":     map[string]any{"type": "string", "enum": []any{"code", "markdown"}, "description": "Cell type when creating or converting a cell (default code)"},
	}, []string{"notebook_path"})
}
func (notebookTool) ConcurrencySafe() bool { return false }
func (notebookTool) ReadOnly() bool        { return false }

func (notebookTool) Call(ctx context.Context, input map[string]any, tc *Context) Result {
	root, fail := requireCWD(tc)
	if fail.IsError {
		return fail
	}
	path, err := resolvePath(root, stringInput(input, "notebook_path"), botIDFromContext(tc))
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	raw, err := readFileBytes(tc, path)
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	var nb map[string]any
	if err := json.Unmarshal(raw, &nb); err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	cells, _ := nb["cells"].([]any)
	idx := intInput(input, "cell_number", 0)
	src, hasSrc := input["new_source"]
	if !hasSrc {
		if idx < 0 || idx >= len(cells) {
			return Result{Content: fmt.Sprintf("notebook has %d cells", len(cells))}
		}
		return Result{Content: jsonResult(cells[idx])}
	}
	if idx < 0 || idx >= len(cells) {
		cell := map[string]any{
			"cell_type": "code",
			"source":    src,
			"metadata":  map[string]any{},
			"outputs":   []any{},
		}
		if t := stringInput(input, "cell_type"); t != "" {
			cell["cell_type"] = t
		}
		cells = append(cells, cell)
	} else {
		row, _ := cells[idx].(map[string]any)
		if row == nil {
			row = map[string]any{}
		}
		row["source"] = src
		if t := stringInput(input, "cell_type"); t != "" {
			row["cell_type"] = t
		}
		cells[idx] = row
	}
	nb["cells"] = cells
	out, err := json.MarshalIndent(nb, "", "  ")
	if err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	if err := writeFile(tc, path, out); err != nil {
		return Result{Content: err.Error(), IsError: true}
	}
	return Result{Content: fmt.Sprintf("Updated notebook cell %d in %s", idx, path)}
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
