package kernel

import (
	"strings"
	"testing"
)

const memorySample = `# Index
- 偏好 / 纠错 / 项目决策 / 外部入口

## Index
- IM → ## IM
- 测试机 → ## 环境

## 项目 现状（10-27 15:50）
后端已合并 12 个单。

## 项目 用户 10-27 16:29 的决定（原话）
「这个版本先不做 AI 研判。」

## 项目 进行中 / 待办
- 1001 告警摘要
- 1002 跨节点同步

## 待用户定（不要因此卡住）
- #112 内置检测规则

## 已完成近况
- 1003 已修复

## 每日早报
1. AI 新闻……

## 用户偏好
- 回复要短，先说结论。

## 环境
- 项目 测试机 203.0.113.122
`

// TestSplitMemoryKeepsPreambleAndSections 切分保留首个标题之前的内容与每节正文。
func TestSplitMemoryKeepsPreambleAndSections(t *testing.T) {
	docs := SplitMemory(memorySample)
	if len(docs) < 9 {
		t.Fatalf("docs=%d want >= 9", len(docs))
	}
	if docs[0].Title != "" || !strings.Contains(docs[0].Body, "# Index") {
		t.Fatalf("preamble=%+v", docs[0])
	}
	titles := make([]string, 0, len(docs))
	for _, d := range docs {
		titles = append(titles, d.Title)
	}
	for _, want := range []string{"用户偏好", "环境", "待用户定（不要因此卡住）", "项目 进行中 / 待办"} {
		if !containsString(titles, want) {
			t.Fatalf("missing title %q in %v", want, titles)
		}
	}
}

// TestSplitMemoryWithoutHeadings 没有二级标题时整份是一个章节。
func TestSplitMemoryWithoutHeadings(t *testing.T) {
	docs := SplitMemory("# Index\n- 偏好\n")
	if len(docs) != 1 || docs[0].Title != "" || !strings.Contains(docs[0].Body, "偏好") {
		t.Fatalf("docs=%+v", docs)
	}
	if got := SplitMemory("   \n\n"); got != nil {
		t.Fatalf("blank body docs=%+v", got)
	}
}

// TestMemoryTierOfClassifies 归档只看流水类标题，未知标题归常驻。
func TestMemoryTierOfClassifies(t *testing.T) {
	cases := map[string]MemoryTier{
		"":             TierAlways,
		"Index":        TierAlways,
		"项目 现状（10-27）": TierAlways,
		"用户偏好":         TierAlways,
		"环境":           TierAlways,
		"项目 用户 10-27 的决定（原话）": TierArchive,
		"每日早报":         TierArchive,
		"周报":           TierArchive,
		"项目 进行中 / 待办":  TierWorking,
		"待用户定（不要因此卡住）": TierWorking,
		"已完成近况":        TierWorking,
		"岗位台账":         TierWorking,
	}
	for title, want := range cases {
		if got := MemoryTierOf(MemorySectionDoc{Title: title}); got != want {
			t.Errorf("MemoryTierOf(%q)=%v want %v", title, got, want)
		}
	}
}

// TestRenderMemoryKeepsWorkingDropsArchive 台账与常驻出全文，归档只出索引。
func TestRenderMemoryKeepsWorkingDropsArchive(t *testing.T) {
	body, demoted := RenderMemory(SplitMemory(memorySample), nil)
	if !demoted {
		t.Fatal("archive sections exist, demoted must be true")
	}
	for _, keep := range []string{"## 用户偏好", "回复要短", "## 环境", "203.0.113.122", "## 项目 进行中 / 待办", "1001"} {
		if !strings.Contains(body, keep) {
			t.Fatalf("missing %q:\n%s", keep, body)
		}
	}
	for _, drop := range []string{"这个版本先不做 AI 研判", "AI 新闻……"} {
		if strings.Contains(body, drop) {
			t.Fatalf("archive body must stay out: %q\n%s", drop, body)
		}
	}
	if !strings.Contains(body, "## 归档（按需读取）") || !strings.Contains(body, "每日早报") {
		t.Fatalf("archive index missing:\n%s", body)
	}
}

// TestRenderMemoryShrinksWhenArchiveIsLarge 归档占大头时分层后显著变小，且章节顺序不变。
func TestRenderMemoryShrinksWhenArchiveIsLarge(t *testing.T) {
	docs := SplitMemory(memorySample)
	archive := strings.Repeat("- 10-27 用户原话记录：先不做 AI 研判。\n", 200)
	docs = append(docs, MemorySectionDoc{Title: "项目 历史决议原话", Body: archive})

	body, _ := RenderMemory(docs, nil)
	source := len(archive) + len(memorySample)
	if len(body)*3 >= source {
		t.Fatalf("layered body=%d should be far below source=%d", len(body), source)
	}
	if strings.Contains(body, "先不做 AI 研判") {
		t.Fatal("archive body leaked into layered output")
	}
}

// TestRenderMemoryKeepsOrder 分层不改章节顺序。
func TestRenderMemoryKeepsOrder(t *testing.T) {
	body, _ := RenderMemory(SplitMemory(memorySample), nil)
	first := strings.Index(body, "## 项目 现状")
	second := strings.Index(body, "## 用户偏好")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("section order broken:\n%s", body)
	}
}

// TestRenderMemoryOverBudgetDemotesWorking 超预算时台账也转索引。
func TestRenderMemoryOverBudgetDemotesWorking(t *testing.T) {
	big := strings.Repeat("台账内容", MemoryRenderLimit/2)
	docs := []MemorySectionDoc{
		{Title: "Index", Body: "- 索引"},
		{Title: "项目 进行中 / 待办", Body: big},
		{Title: "每日早报", Body: "早报内容"},
	}
	body, demoted := RenderMemory(docs, nil)
	if !demoted {
		t.Fatal("over budget must report demoted")
	}
	if strings.Contains(body, "台账内容") {
		t.Fatal("over-budget working section must be demoted to index")
	}
	if len([]rune(body)) > MemoryRenderLimit {
		t.Fatalf("body runes=%d over limit", len([]rune(body)))
	}
	if !strings.Contains(body, "## Index") {
		t.Fatalf("always section must survive:\n%s", body[:200])
	}
}

// TestRenderMemoryEmpty 空记忆不产生正文。
func TestRenderMemoryEmpty(t *testing.T) {
	if body, demoted := RenderMemory(nil, nil); body != "" || demoted {
		t.Fatalf("body=%q demoted=%v", body, demoted)
	}
}

// TestRenderMemoryAlwaysKeepsStandingOnly 常驻进 rules，台账与归档正文都不出现。
func TestRenderMemoryAlwaysKeepsStandingOnly(t *testing.T) {
	body := RenderMemoryAlways(SplitMemory(memorySample))
	for _, keep := range []string{"## 用户偏好", "回复要短", "## 环境", "203.0.113.122", "## 项目 现状"} {
		if !strings.Contains(body, keep) {
			t.Fatalf("missing always %q:\n%s", keep, body)
		}
	}
	for _, drop := range []string{"## 项目 进行中 / 待办", "1001", "这个版本先不做 AI 研判", "## 每日早报", "## 归档"} {
		if strings.Contains(body, drop) {
			t.Fatalf("non-always leaked into rules body: %q\n%s", drop, body)
		}
	}
}

// TestRenderMemoryCursorPromptOmitsAlways 逐轮前缀只留台账与归档索引。
func TestRenderMemoryCursorPromptOmitsAlways(t *testing.T) {
	body, demoted := RenderMemoryCursorPrompt(SplitMemory(memorySample))
	if !demoted {
		t.Fatal("archive sections exist, demoted must be true")
	}
	for _, keep := range []string{"## 项目 进行中 / 待办", "1001", "## 待用户定", "## 已完成近况", "## 归档（按需读取）", "每日早报"} {
		if !strings.Contains(body, keep) {
			t.Fatalf("missing prompt %q:\n%s", keep, body)
		}
	}
	for _, drop := range []string{"## 用户偏好", "回复要短", "## 环境", "203.0.113.122", "这个版本先不做 AI 研判"} {
		if strings.Contains(body, drop) {
			t.Fatalf("always/archive body leaked into cursor prompt: %q\n%s", drop, body)
		}
	}
}

// TestMemoryAlwaysFingerprintIgnoresWorking 台账变化不影响常驻指纹。
func TestMemoryAlwaysFingerprintIgnoresWorking(t *testing.T) {
	base := SplitMemory(memorySample)
	a := MemoryAlwaysFingerprint(base)
	// base[0] is the preamble and is deliberately left unchanged
	changedWorking := append([]MemorySectionDoc{}, base...)
	for i, doc := range changedWorking {
		if MemoryTierOf(doc) == TierWorking {
			changedWorking[i].Body = doc.Body + "\n- extra"
		}
	}
	if got := MemoryAlwaysFingerprint(changedWorking); got != a {
		t.Fatalf("working edits must keep always fingerprint: %s vs %s", a, got)
	}
	changedAlways := append([]MemorySectionDoc{}, base...)
	for i, doc := range changedAlways {
		if doc.Title == "用户偏好" {
			changedAlways[i].Body = "- 新偏好"
		}
	}
	if got := MemoryAlwaysFingerprint(changedAlways); got == a {
		t.Fatal("always edits must change fingerprint")
	}
}

// TestMemoryFingerprintTracksContent 指纹随内容变化，与顺序无关之外保持稳定。
func TestMemoryFingerprintTracksContent(t *testing.T) {
	a := MemoryFingerprint(SplitMemory("## 环境\n- A"))
	if a == "" {
		t.Fatal("empty fingerprint")
	}
	if again := MemoryFingerprint(SplitMemory("## 环境\n- A")); again != a {
		t.Fatalf("fingerprint unstable: %s vs %s", a, again)
	}
	if b := MemoryFingerprint(SplitMemory("## 环境\n- B")); b == a {
		t.Fatal("fingerprint must change with content")
	}
}

// TestUpsertMemorySectionReplacesDutyLedger 岗位台账可追加与替换，并作为 L2 注入。
func TestUpsertMemorySectionReplacesDutyLedger(t *testing.T) {
	body := "# Index\n- 入口\n\n## 用户偏好\n- 短回复\n"
	next := UpsertMemorySection(body, DutyLedgerTitle, "- 日期：2026-11-10\n- 今日已完成：早报已发 08:40")
	if got := MemorySectionBody(next, DutyLedgerTitle); !strings.Contains(got, "早报已发 08:40") {
		t.Fatalf("ledger=%q", got)
	}
	next = UpsertMemorySection(next, DutyLedgerTitle, "- 日期：2026-11-10\n- 今日已完成：早报已发 08:40；清理")
	if strings.Count(next, "## "+DutyLedgerTitle) != 1 {
		t.Fatalf("duplicate ledger sections:\n%s", next)
	}
	if !strings.Contains(MemorySectionBody(next, DutyLedgerTitle), "清理") {
		t.Fatalf("replace failed:\n%s", next)
	}
	rendered, _ := RenderMemory(SplitMemory(next), nil)
	if !strings.Contains(rendered, "早报已发 08:40") || !strings.Contains(rendered, "## "+DutyLedgerTitle) {
		t.Fatalf("duty ledger must inject as working tier:\n%s", rendered)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func sectionBodies(docs []MemorySectionDoc) []string {
	out := make([]string, 0, len(docs))
	for _, doc := range docs {
		out = append(out, "## "+doc.Title+"\n"+doc.Body+"\n")
	}
	return out
}
