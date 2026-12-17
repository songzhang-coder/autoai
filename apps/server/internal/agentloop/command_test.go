package agentloop

import "testing"

func TestParseCommandSlashAndXML(t *testing.T) {
	t.Parallel()
	name, args, ok := parseCommand("/debug https://example.test/matter?id=1")
	if !ok || name != "debug" || args != "https://example.test/matter?id=1" {
		t.Fatalf("slash name=%q args=%q ok=%v", name, args, ok)
	}
	name, args, ok = parseCommand("/debug\thttps://x")
	if !ok || name != "debug" || args != "https://x" {
		t.Fatalf("tab name=%q args=%q ok=%v", name, args, ok)
	}
	xml := "<command-message>debug</command-message>\n<command-name>/debug</command-name>\n<command-args>https://example.test/a</command-args>"
	name, args, ok = parseCommand(xml)
	if !ok || name != "debug" || args != "https://example.test/a" {
		t.Fatalf("xml name=%q args=%q ok=%v", name, args, ok)
	}
	if _, _, ok = parseCommand("please debug this"); ok {
		t.Fatal("plain text is not a command")
	}
}

func TestResolveSkillIgnoresUnknownAndBuiltins(t *testing.T) {
	t.Parallel()
	names := []string{"debug", "development", "selftest"}
	skill, args, ok := resolveSkill("/debug https://x", names)
	if !ok || skill != "debug" || args != "https://x" {
		t.Fatalf("got skill=%q args=%q ok=%v", skill, args, ok)
	}
	skill, args, ok = resolveSkill("/selftest CRUD task", names)
	if !ok || skill != "selftest" || args != "CRUD task" {
		t.Fatalf("selftest skill=%q args=%q ok=%v", skill, args, ok)
	}
	if _, _, ok = resolveSkill("/shrug hi", names); ok {
		t.Fatal("unknown slash must not resolve as skill")
	}
	if _, _, ok = resolveSkill("/clear", names); ok {
		t.Fatal("clear is builtin, not a skill")
	}
	xml := "<command-name>/debug</command-name>\n<command-args>url</command-args>"
	skill, args, ok = resolveSkill(xml, names)
	if !ok || skill != "debug" || args != "url" {
		t.Fatalf("xml skill=%q args=%q ok=%v", skill, args, ok)
	}
}

func TestCommandNameFromXMLClear(t *testing.T) {
	t.Parallel()
	if commandName("<command-name>/clear</command-name>") != "clear" {
		t.Fatal(commandName("<command-name>/clear</command-name>"))
	}
	if commandName("/compact now") != "compact" {
		t.Fatal(commandName("/compact now"))
	}
}
