package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/desktop"
)

// 技能按目录加载：入口文档正文进上下文，目录内其余文件列清单，
// 小文本文件（脚本 / 参考文档）直接内联，大文件与二进制给绝对路径按需 Read。
const (
	skillInlineMaxFileBytes  = 4 << 10
	skillInlineMaxTotalBytes = 16 << 10
)

// SkillRef 一条可用技能：Dir 为技能目录相对工作空间根的路径，Path 为它在终端上的绝对路径。
type SkillRef struct {
	Name string
	Dir  string
	Path string
}

// LoadedSkill 是一次成功读到的技能：入口文档正文、终端上的目录与入口文档路径、目录内文件清单。
type LoadedSkill struct {
	Name    string
	Dir     string
	Path    string
	Content string
	Files   []SkillEntry
}

// SkillEntry 技能目录里的一个文件：Rel 相对技能目录，Path 为终端上的绝对路径，Body 为内联的正文（未内联为空）。
type SkillEntry struct {
	Rel   string
	Bytes int64
	Path  string
	Body  string
}

// LoadSkill 经工作空间读取技能：入口文档正文与目录清单，容量允许的小文本文件一并读出内联。
func LoadSkill(ctx context.Context, desk desktop.Executor, skills []SkillRef, name string) (LoadedSkill, error) {
	name = strings.TrimSpace(name)
	if !plugins.SafeName(name) {
		return LoadedSkill{}, os.ErrInvalid
	}
	var sk SkillRef
	for _, s := range skills {
		if s.Name == name {
			sk = s
			break
		}
	}
	if sk.Name == "" {
		return LoadedSkill{}, fmt.Errorf("skill %s: %w", name, os.ErrNotExist)
	}
	if desk == nil {
		return LoadedSkill{}, errors.New("会话没有工作空间，无法读取技能")
	}
	raw, _, err := desk.Read(ctx, path.Join(sk.Dir, plugins.SkillEntryFile))
	if err != nil {
		return LoadedSkill{}, fmt.Errorf("skill %s: %w", name, err)
	}
	ents, err := desk.ReadDir(ctx, sk.Dir, true)
	if err != nil {
		return LoadedSkill{}, fmt.Errorf("skill %s: %w", name, err)
	}
	var files []SkillEntry
	inlineBytes := 0
	for _, e := range ents {
		if e.IsDir {
			continue
		}
		rel := path.Clean(strings.ReplaceAll(e.Name, `\`, "/"))
		f := SkillEntry{Rel: rel, Bytes: e.Size, Path: desktop.WorkspacePath(sk.Path, rel)}
		if rel != plugins.SkillEntryFile && e.Size > 0 && e.Size <= skillInlineMaxFileBytes && inlineBytes+int(e.Size) <= skillInlineMaxTotalBytes {
			if body, ok := readInline(ctx, desk, path.Join(sk.Dir, rel)); ok {
				f.Body = body
				inlineBytes += len(body)
			}
		}
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Rel < files[j].Rel })
	return LoadedSkill{
		Name:    name,
		Dir:     sk.Path,
		Path:    desktop.WorkspacePath(sk.Path, plugins.SkillEntryFile),
		Content: string(raw),
		Files:   files,
	}, nil
}

// readInline 读可内联的文本正文；二进制、超限或读不到时返回 false。
func readInline(ctx context.Context, desk desktop.Executor, p string) (string, bool) {
	raw, _, err := desk.Read(ctx, p)
	if err != nil || len(raw) == 0 || len(raw) > skillInlineMaxFileBytes {
		return "", false
	}
	if strings.IndexByte(string(raw), 0) >= 0 || !utf8.Valid(raw) {
		return "", false
	}
	return string(raw), true
}

// FormatSkillPrompt 拼一次技能加载：Base directory 行 + 入口文档正文 + 目录文件清单 + 可选 Arguments。
func FormatSkillPrompt(loaded LoadedSkill, args string) string {
	var b strings.Builder
	if loaded.Dir != "" {
		fmt.Fprintf(&b, "Base directory for this skill: %s\n\n", loaded.Dir)
	}
	b.WriteString(loaded.Content)
	if listing := skillFilesSection(loaded); listing != "" {
		b.WriteString("\n\n")
		b.WriteString(listing)
	}
	if strings.TrimSpace(args) != "" {
		b.WriteString("\n\nArguments:\n")
		b.WriteString(args)
	}
	return b.String()
}

// skillFilesSection 渲染技能目录清单：入口文档之外的文件逐条列出，
// 已内联的文本文件附正文，其余给出终端上的绝对路径供 Read / Bash 取用。
func skillFilesSection(loaded LoadedSkill) string {
	if len(loaded.Files) == 0 {
		return ""
	}
	var b strings.Builder
	var bodies []SkillEntry
	b.WriteString("Skill files (relative to the base directory above):\n")
	for _, f := range loaded.Files {
		switch {
		case f.Rel == plugins.SkillEntryFile:
			fmt.Fprintf(&b, "- %s (%s)\n", f.Rel, humanBytes(f.Bytes))
		case f.Body != "":
			fmt.Fprintf(&b, "- %s (%s, inlined below)\n", f.Rel, humanBytes(f.Bytes))
			bodies = append(bodies, f)
		default:
			fmt.Fprintf(&b, "- %s (%s) — read %s when needed\n", f.Rel, humanBytes(f.Bytes), f.Path)
		}
	}
	for _, f := range bodies {
		fmt.Fprintf(&b, "\n--- %s ---\n%s\n", f.Rel, strings.TrimRight(f.Body, "\n"))
	}
	return b.String()
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}
