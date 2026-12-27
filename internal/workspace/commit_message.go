package workspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CommitInput describes what the panel's commit button would record, without
// changing the index. It is comparable so a slow result can be discarded.
type CommitInput struct {
	Branch, Changes, Fallback string
	Staged                    bool
	fingerprint               [sha256.Size]byte
}

func ReadCommitInput(ctx context.Context, dir string) (CommitInput, error) {
	st := ReadStatus(ctx, dir)
	if !st.Repo || st.Err != "" {
		return CommitInput{}, errors.New("无法读取 Git 改动")
	}
	if !st.Dirty() {
		return CommitInput{}, errors.New("没有可提交的改动")
	}
	for _, ch := range st.Changed {
		if ch.Conflict {
			return CommitInput{}, errors.New("请先解决合并冲突")
		}
	}
	files := st.Staged
	staged := len(files) > 0
	if !staged {
		files = append(st.Changed, st.Untracked...)
	}
	result := CommitInput{Branch: st.Branch, Staged: staged}
	if err := result.fingerprintChanges(ctx, st); err != nil {
		return CommitInput{}, fmt.Errorf("无法核对 Git 改动: %w", err)
	}
	verb := "更新"
	switch files[0].Letter() {
	case "A", "U":
		verb = "新增"
	case "D":
		verb = "删除"
	case "R":
		verb = "重命名"
	}
	if len(files) > 1 {
		result.Fallback = fmt.Sprintf("更新 %s 等 %d 个文件", filepath.Base(files[0].Path), len(files))
	} else {
		result.Fallback = verb + " " + filepath.Base(files[0].Path)
	}

	var summary strings.Builder
	var tracked, added []string
	for i, ch := range files {
		if i >= 80 || summary.Len() >= 4096 {
			fmt.Fprintf(&summary, "…另有 %d 个文件\n", len(files)-i)
			break
		}
		fmt.Fprintf(&summary, "%s %q", ch.Letter(), ch.Path)
		if ch.OrigPath != "" {
			fmt.Fprintf(&summary, " (原路径 %q)", ch.OrigPath)
		}
		summary.WriteByte('\n')
		if ch.Binary || omitCommitContent(ch.Path) || omitCommitContent(ch.OrigPath) {
			continue
		}
		if ch.Untracked {
			added = append(added, ch.Path)
		} else {
			tracked = append(tracked, ch.Path)
		}
	}
	if len(tracked) > 0 {
		patch, err := commitPatch(ctx, st.Root, tracked, staged)
		if err != nil {
			return CommitInput{}, errors.New("无法读取 Git 差异")
		}
		summary.WriteString(patch)
	}
	if len(added) > 0 {
		root, err := os.OpenRoot(st.Root)
		if err != nil {
			return CommitInput{}, err
		}
		defer root.Close()
		for _, name := range added {
			if summary.Len() >= 20<<10 {
				break
			}
			info, err := root.Lstat(name)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			f, err := root.Open(name)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, 1536))
			f.Close()
			if err == nil && !isBinary(data) {
				fmt.Fprintf(&summary, "\n新增 %q:\n%s\n", name, data)
			}
		}
	}
	result.Changes = strings.ToValidUTF8(summary.String(), "")
	return result, ctx.Err()
}

// Only Changes goes to the model. The local fingerprint covers the entire
// commit scope, including omitted files and bytes beyond the preview limits.
func (input *CommitInput) fingerprintChanges(ctx context.Context, st Status) error {
	h := sha256.New()
	args := []string{"-C", st.Root, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames"}
	if input.Staged {
		// The index already has full object IDs, even for binary files.
		args = append(args, "--cached", "--raw", "--no-abbrev", "-z")
	} else {
		// Raw working-tree diffs use zero object IDs for modified files.
		args = append(args, "--binary", "--full-index", "-U0")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdout = h
	if err := cmd.Run(); err != nil {
		return err
	}
	if !input.Staged && len(st.Untracked) != 0 {
		root, err := os.OpenRoot(st.Root)
		if err != nil {
			return err
		}
		defer root.Close()
		buf := make([]byte, 64<<10)
		for _, file := range st.Untracked {
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := root.Lstat(file.Path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "\x00%q %o ", file.Path, info.Mode())
			switch {
			case info.Mode().IsRegular():
				sum, err := hashCommitFile(ctx, root, file.Path, buf)
				if err != nil {
					return err
				}
				h.Write(sum)
			case info.Mode()&os.ModeSymlink != 0:
				target, err := root.Readlink(file.Path)
				if err != nil {
					return err
				}
				fmt.Fprintf(h, "%q", target)
			case info.IsDir():
				// With --untracked-files=all Git reports embedded repos as directories.
				head, err := gitOutput(ctx, filepath.Join(st.Root, file.Path), "rev-parse", "--verify", "HEAD")
				if err != nil {
					return err
				}
				io.WriteString(h, head)
			}
		}
	}
	h.Sum(input.fingerprint[:0])
	return ctx.Err()
}

func hashCommitFile(ctx context.Context, root *os.Root, name string, buf []byte) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	for ctx.Err() == nil {
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			return h.Sum(nil), nil
		}
		if err != nil {
			return nil, err
		}
	}
	return nil, ctx.Err()
}

// Report filenames only for common credential files and dependency locks.
func omitCommitContent(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	switch base {
	case ".npmrc", ".netrc", ".pypirc", "auth.json", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa",
		"go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock":
		return true
	}
	return strings.HasPrefix(base, ".env") || strings.Contains(base, "secret") || strings.Contains(base, "credential") ||
		strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12")
}

func commitPatch(ctx context.Context, root string, paths []string, staged bool) (string, error) {
	args := []string{"-C", root, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-U1"}
	if staged {
		args = append(args, "--cached")
	}
	cmd := exec.CommandContext(ctx, "git", append(append(args, "--"), paths...)...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	const limit = 12 << 10
	data, err := io.ReadAll(io.LimitReader(out, limit+1))
	out.Close()
	waitErr := cmd.Wait()
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return string(data[:limit]) + "\n…\n", ctx.Err()
	}
	return string(data), waitErr
}
