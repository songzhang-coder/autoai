package plugins

import (
	"strings"
	"testing"
)

func TestParseSkillDescriptionFolded(t *testing.T) {
	t.Parallel()
	raw := "---\nname: testcase\ndescription: >-\n  编写测试用例、创建测试用例：写到 .auto/test/<用例名>/ 目录。\n---\n\n# Body\n"
	got := ParseSkillDescription(raw)
	if !strings.Contains(got, "编写测试用例") || !strings.Contains(got, ".auto/test/") {
		t.Fatalf("got %q", got)
	}
}
