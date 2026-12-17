package install

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// StaticWebRel 相对 Prefix 的前端静态目录（与 env.example 里 WS_STATIC_DIR 一致）。
const StaticWebRel = "dist/web"

// WebDir 返回当前布局下前端静态目录绝对路径。
func (o Options) WebDir() string {
	o = normalize(o)
	return filepath.Join(o.Prefix, StaticWebRel)
}

// resolveWebPackage 解析前端包路径：显式 --web 优先，否则在可执行文件同目录找 autoai-*-web.tar.gz。
func resolveWebPackage(explicit, selfExe string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", fmt.Errorf("解析 --web：%w", err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("--web=%s：%w", abs, err)
		}
		if info.IsDir() {
			if !hasWebIndex(abs) {
				return "", fmt.Errorf("--web=%s 不是含 index.html 的前端目录", abs)
			}
			return abs, nil
		}
		lower := strings.ToLower(abs)
		if !strings.HasSuffix(lower, ".tar.gz") && !strings.HasSuffix(lower, ".tgz") {
			return "", fmt.Errorf("--web=%s 须是 .tar.gz / .tgz 或前端目录", abs)
		}
		return abs, nil
	}
	dir := filepath.Dir(selfExe)
	hit, err := newestWebArchive(dir)
	if err != nil {
		return "", err
	}
	if hit != "" {
		return hit, nil
	}
	cwd, err := os.Getwd()
	if err == nil && cwd != dir {
		hit, err = newestWebArchive(cwd)
		if err != nil {
			return "", err
		}
		if hit != "" {
			return hit, nil
		}
	}
	return "", nil
}

// newestWebArchive 在目录内找最新的 autoai-*-web.tar.gz。
func newestWebArchive(dir string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "autoai-*-web.tar.gz"))
	if err != nil {
		return "", err
	}
	tgz, err := filepath.Glob(filepath.Join(dir, "autoai-*-web.tgz"))
	if err != nil {
		return "", err
	}
	matches = append(matches, tgz...)
	if len(matches) == 0 {
		return "", nil
	}
	sort.Slice(matches, func(i, j int) bool {
		ai, _ := os.Stat(matches[i])
		aj, _ := os.Stat(matches[j])
		if ai == nil || aj == nil {
			return matches[i] > matches[j]
		}
		return ai.ModTime().After(aj.ModTime())
	})
	return matches[0], nil
}

func hasWebIndex(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && !info.IsDir()
}

// installWebAssets 把前端包铺到 webDir；已有 index 且未提供新包时保留现状。
func installWebAssets(webPkg, webDir string, out io.Writer) error {
	if err := os.MkdirAll(webDir, 0o755); err != nil {
		return err
	}
	if strings.TrimSpace(webPkg) == "" {
		if hasWebIndex(webDir) {
			fmt.Fprintf(out, "    保留已有前端 %s\n", webDir)
			return nil
		}
		return fmt.Errorf("未找到前端包：传 --web <tar.gz|dir>，或把 autoai-*-web.tar.gz 放在可执行文件同目录")
	}

	fmt.Fprintf(out, "==> 安装前端到 %s\n", webDir)
	info, err := os.Stat(webPkg)
	if err != nil {
		return err
	}
	staging := webDir + ".new"
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	if info.IsDir() {
		fmt.Fprintf(out, "    复制目录 %s\n", webPkg)
		if err := copyDirContents(webPkg, staging); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(out, "    解压 %s\n", webPkg)
		if err := extractTarGz(webPkg, staging); err != nil {
			return err
		}
	}
	if !hasWebIndex(staging) {
		return fmt.Errorf("前端包缺少 index.html：%s", webPkg)
	}

	backup := webDir + ".bak"
	_ = os.RemoveAll(backup)
	if hasWebIndex(webDir) {
		if err := os.Rename(webDir, backup); err != nil {
			return fmt.Errorf("备份旧前端: %w", err)
		}
	} else {
		_ = os.RemoveAll(webDir)
	}
	if err := os.Rename(staging, webDir); err != nil {
		if _, bakErr := os.Stat(backup); bakErr == nil {
			_ = os.Rename(backup, webDir)
		}
		return fmt.Errorf("切换前端目录: %w", err)
	}
	_ = os.RemoveAll(backup)
	fmt.Fprintf(out, "    已更新 %s\n", webDir)
	return nil
}

// extractTarGz 把 gzip tar 解到 dest（已存在的空目录）。
func extractTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, ".."+string(os.PathSeparator)) || name == ".." {
			return fmt.Errorf("非法路径：%s", hdr.Name)
		}
		target := filepath.Join(destAbs, name)
		rel, err := filepath.Rel(destAbs, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("非法路径：%s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, 0:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode)
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		default:
			// 跳过符号链接等，前端静态包不需要。
		}
	}
	return nil
}

// copyDirContents 递归复制 src 目录内容到 dest。
func copyDirContents(src, dest string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dest, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}
