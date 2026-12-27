package workspace

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SearchOptions is what the search field's toggles and filters set: how the
// pattern is read, and which files it looks in.
type SearchOptions struct {
	CaseSensitive bool
	WholeWord     bool
	Regex         bool
	Include       string // comma-separated globs, "*.go, src/**"
	Exclude       string // comma-separated globs, "dist, *.min.js"
}

// Hit is one matching line.
type Hit struct {
	Path string // relative to the folder searched
	Line int
	Text string
}

// Result is what a search found.
type Result struct {
	Query     string
	Hits      []Hit
	Files     int
	Truncated bool
	Took      time.Duration
	Err       string
}

// Folders that never earn a hit: dependency and build output.
var skipDirs = []string{".git", "node_modules", "dist", "build", "target", "vendor", ".next", ".venv"}

// Search looks for query under root, one line of context per match, using
// ripgrep when it is installed, with a native fallback on Windows.
func Search(ctx context.Context, root, query string, opts SearchOptions, limit int) Result {
	started := time.Now()
	res := Result{Query: query}
	if strings.TrimSpace(query) == "" {
		return res
	}
	if limit <= 0 {
		limit = 300
	}
	include := globs(opts.Include)
	exclude := globs(opts.Exclude)
	filter := compileFilter(include, exclude)
	var out []byte
	var err error
	if rg, lookErr := exec.LookPath("rg"); lookErr == nil {
		args := []string{
			"--line-number", "--no-heading", "--color", "never",
			// A long line is cut and still shown, rather than dropped:
			// "preview" keeps the match that --max-columns would hide.
			"--max-columns", "400", "--max-columns-preview",
			"--max-count", "40", "--max-filesize", "2M",
		}
		if opts.CaseSensitive {
			args = append(args, "--case-sensitive")
		} else {
			args = append(args, "--ignore-case")
		}
		if opts.WholeWord {
			args = append(args, "--word-regexp")
		}
		if !opts.Regex {
			args = append(args, "--fixed-strings")
		}
		for _, g := range skipDirs {
			args = append(args, "--glob", "!"+g)
		}
		for _, g := range include {
			args = append(args, "--glob", g)
		}
		for _, g := range exclude {
			args = append(args, "--glob", "!"+g)
		}
		args = append(args, "--", query, ".")
		cmd := exec.CommandContext(ctx, rg, args...)
		cmd.Dir = root
		out, err = cmd.Output()
	} else if runtime.GOOS == "windows" {
		return searchFiles(ctx, root, res, opts, filter, limit, started)
	} else {
		args := []string{"-rnI", "--binary-files=without-match"}
		if !opts.CaseSensitive {
			args = append(args, "-i")
		}
		if opts.WholeWord {
			args = append(args, "-w")
		}
		if opts.Regex {
			args = append(args, "-E")
		} else {
			args = append(args, "-F")
		}
		for _, d := range skipDirs {
			args = append(args, "--exclude-dir="+d)
		}
		// grep's own globs only name base names, so a filter with a folder
		// in it would drop hits it should keep; the hits are filtered here
		// instead, by the same matcher a replace uses.
		args = append(args, "--", query, ".")
		cmd := exec.CommandContext(ctx, "grep", args...)
		cmd.Dir = root
		out, err = cmd.Output()
	}
	if err != nil {
		// grep and rg both exit 1 when nothing matched.
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 && len(out) == 0 {
			res.Took = time.Since(started)
			return res
		}
		if ctx.Err() != nil {
			res.Err = "搜索已取消"
			return res
		}
		res.Took = time.Since(started)
		if len(out) == 0 {
			res.Err = err.Error()
			return res
		}
	}
	var keep func(string) bool
	if filter.active() {
		keep = filter.match
	}
	res.Hits, res.Files, res.Truncated = parseHits(string(out), limit, keep)
	res.Took = time.Since(started)
	return res
}

func searchFiles(ctx context.Context, root string, res Result, opts SearchOptions, filter fileFilter, limit int, started time.Time) Result {
	re, err := searchPattern(res.Query, opts)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	err = filepath.WalkDir(root, func(name string, entry os.DirEntry, err error) error {
		if err != nil {
			if name == root {
				return err
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == root {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if slices.Contains(skipDirs, entry.Name()) || filter.excludedDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !filter.match(rel) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() > 2<<20 {
			return nil
		}
		data, err := os.ReadFile(name)
		if err != nil || isBinary(data) {
			return nil
		}
		if !res.addLines(rel, string(data), re, limit) {
			return filepath.SkipAll
		}
		return nil
	})
	if ctx.Err() != nil {
		res.Err = "搜索已取消"
	} else if err != nil {
		res.Err = err.Error()
	}
	res.Took = time.Since(started)
	return res
}

// addLines uses the same line numbers and per-file cap for the native
// search and unsaved editor buffers as for ripgrep.
func (res *Result) addLines(rel, text string, re *regexp.Regexp, limit int) bool {
	n, matches := 0, 0
	for line := range strings.Lines(text) {
		n++
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if !re.MatchString(line) {
			continue
		}
		if len(res.Hits) >= limit {
			res.Truncated = true
			return false
		}
		res.Hits = append(res.Hits, Hit{Path: rel, Line: n, Text: clip(line)})
		matches++
		if matches == 1 {
			res.Files++
		}
		if matches >= 40 {
			break
		}
	}
	return true
}

// WithBuffer replaces one file's matching lines, preserving the position of
// its group and leaving the source result (which may still be on screen) intact.
func (res Result) WithBuffer(rel, text string, opts SearchOptions, limit int) Result {
	if res.Query == "" || res.Err != "" || !filepath.IsLocal(rel) || limit <= 0 {
		return res
	}
	filter := compileFilter(globs(opts.Include), globs(opts.Exclude))
	if !filter.match(rel) {
		return res
	}
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		if slices.Contains(skipDirs, path.Base(dir)) || filter.excludedDir(dir) {
			return res
		}
	}
	re, err := searchPattern(res.Query, opts)
	if err != nil {
		return res
	}
	var updated Result
	updated.addLines(rel, text, re, limit)
	first := slices.IndexFunc(res.Hits, func(h Hit) bool { return h.Path == rel })
	if first < 0 {
		first = len(res.Hits)
	}
	last := first
	for last < len(res.Hits) && res.Hits[last].Path == rel {
		last++
	}
	if slices.Equal(res.Hits[first:last], updated.Hits) {
		return res
	}
	res.Hits = slices.Replace(slices.Clone(res.Hits), first, last, updated.Hits...)
	res.Truncated = res.Truncated || updated.Truncated || len(res.Hits) > limit
	res.Hits = res.Hits[:min(limit, len(res.Hits))]
	res.Files = 0
	for i, hit := range res.Hits {
		if i == 0 || hit.Path != res.Hits[i-1].Path {
			res.Files++
		}
	}
	return res
}

// parseHits reads "path:line:text" rows, as rg and grep both print them. A
// row the file filter drops does not count toward the limit, and a line
// longer than a screen is cut rather than lost.
func parseHits(out string, limit int, keep func(string) bool) ([]Hit, int, bool) {
	var hits []Hit
	files := 0
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		path, rest, ok := cutPath(line)
		if !ok {
			continue
		}
		numStr, text, ok := cutPath(rest)
		if !ok {
			continue
		}
		num, convErr := strconv.Atoi(numStr)
		if convErr != nil {
			continue
		}
		if keep != nil && !keep(path) {
			continue
		}
		if len(hits) >= limit {
			return hits, files, true
		}
		hits = append(hits, Hit{Path: path, Line: num, Text: clip(strings.TrimRight(text, "\r"))})
		if !seen[path] {
			seen[path] = true
			files++
		}
	}
	return hits, files, false
}

// clip keeps a hit's text to one screenful of runes.
func clip(s string) string {
	const most = 400
	if len(s) <= most {
		return s
	}
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	return string(r[:most]) + "…"
}

// cutPath splits "path:rest" at the first colon that is not part of a drive
// letter, which is what ripgrep and grep both print.
func cutPath(s string) (string, string, bool) {
	i := strings.IndexByte(s, ':')
	if i == 1 && len(s) > 2 && (s[2] == '/' || s[2] == '\\') {
		if next := strings.IndexByte(s[2:], ':'); next >= 0 {
			i = next + 2
		}
	}
	if i <= 0 {
		return "", "", false
	}
	path := strings.TrimPrefix(filepath.ToSlash(s[:i]), "./")
	return path, s[i+1:], true
}

func searchPattern(query string, opts SearchOptions) (*regexp.Regexp, error) {
	pattern := regexp.QuoteMeta(query)
	if opts.Regex {
		pattern = query
	}
	if opts.WholeWord {
		pattern = `\b(?:` + pattern + `)\b`
	}
	if !opts.CaseSensitive {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// ReplaceResult says what a replace did.
type ReplaceResult struct {
	Count  int
	Files  int
	Paths  []string
	Failed int    // files that could not be read or written
	Err    string // why nothing ran at all, or why it stopped early
}

// Replace rewrites every match under root, with the same filters the search
// used. A regex pattern keeps its groups in the replacement, as $1.
func Replace(ctx context.Context, root, query, replacement string, opts SearchOptions) ReplaceResult {
	var res ReplaceResult
	if strings.TrimSpace(query) == "" {
		return res
	}
	re, err := searchPattern(query, opts)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	filter := compileFilter(globs(opts.Include), globs(opts.Exclude))
	walkErr := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			// A folder the walk cannot enter does not stop the rest, but
			// it is counted so the result can say so.
			res.Failed++
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if p == root {
				return nil
			}
			for _, s := range skipDirs {
				if d.Name() == s {
					return filepath.SkipDir
				}
			}
			if filter.excludedDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if !filter.match(rel) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() > 4<<20 || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			res.Failed++
			return nil
		}
		if isBinary(data) {
			return nil
		}
		src := string(data)
		if !re.MatchString(src) {
			return nil
		}
		var out string
		if opts.Regex {
			out = re.ReplaceAllString(src, replacement)
		} else {
			// A literal replacement is exactly what was typed: a "$1" in it
			// is text, not a capture group.
			out = re.ReplaceAllStringFunc(src, func(string) string { return replacement })
		}
		if out == src {
			return nil
		}
		if werr := os.WriteFile(p, []byte(out), info.Mode().Perm()); werr != nil {
			res.Failed++
			return nil
		}
		res.Files++
		res.Count += len(re.FindAllStringIndex(src, -1))
		res.Paths = append(res.Paths, rel)
		return nil
	})
	if walkErr != nil {
		res.Err = walkErr.Error()
		if ctx.Err() != nil {
			res.Err = "替换被中断，只改写了一部分"
		}
	}
	return res
}

// globs splits a comma-separated filter, trimming blanks.
func globs(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// glob is one compiled filter pattern.
type glob struct {
	re *regexp.Regexp
	// base is a pattern with no slash: it names a file, wherever it sits,
	// the way gitignore reads it.
	base bool
}

// fileFilter is the include and exclude globs, compiled once so a walk over
// a repository does not compile them again for every file.
type fileFilter struct {
	include []glob
	exclude []glob
}

func compileFilter(include, exclude []string) fileFilter {
	return fileFilter{include: compileGlobs(include), exclude: compileGlobs(exclude)}
}

func compileGlobs(patterns []string) []glob {
	out := make([]glob, 0, len(patterns))
	for _, p := range patterns {
		re, err := globRegexp(p)
		if err != nil {
			// A pattern that does not compile is ignored, as a typo in the
			// filter field should not hide every hit.
			continue
		}
		out = append(out, glob{re: re, base: !strings.ContainsRune(p, '/')})
	}
	return out
}

func (f fileFilter) active() bool {
	return len(f.include) > 0 || len(f.exclude) > 0
}

// match reports whether a slash path passes the include and exclude sets.
func (f fileFilter) match(rel string) bool {
	if !f.active() {
		return true
	}
	if len(f.include) > 0 && !f.included(rel) {
		return false
	}
	return !f.excluded(rel)
}

func (f fileFilter) included(rel string) bool {
	base := path.Base(rel)
	for _, g := range f.include {
		target := rel
		if g.base {
			target = base
		}
		if g.re.MatchString(target) {
			return true
		}
	}
	return false
}

// excluded reports whether a path is named by an exclude pattern. A pattern
// with no slash also names a folder, so "dist" takes everything inside one.
func (f fileFilter) excluded(rel string) bool {
	base := path.Base(rel)
	for _, g := range f.exclude {
		if g.base {
			if g.re.MatchString(base) {
				return true
			}
			for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
				if g.re.MatchString(path.Base(dir)) {
					return true
				}
			}
			continue
		}
		// A folder itself, as "src/gen/**" names the one its files are in.
		if g.re.MatchString(rel) || g.re.MatchString(rel+"/") {
			return true
		}
	}
	return false
}

// excludedDir reports whether an exclude pattern names a folder itself, so
// a walk can skip its whole subtree.
func (f fileFilter) excludedDir(rel string) bool {
	return f.excluded(rel)
}

// globRegexp turns a glob into a regexp where "**" crosses folders and "*"
// stays inside one — the reading the filter field's placeholder promises,
// and the one ripgrep uses.
func globRegexp(p string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				i++
				if i+1 < len(p) && p[i+1] == '/' {
					// "**/" also matches no folder at all, so "**/*.go"
					// finds a file at the top of the tree.
					i++
					b.WriteString(`(?:.*/)?`)
				} else {
					b.WriteString(`.*`)
				}
				continue
			}
			b.WriteString(`[^/]*`)
		case '?':
			b.WriteString(`[^/]`)
		case '[':
			j := i + 1
			if j < len(p) && (p[j] == '!' || p[j] == '^') {
				j++
			}
			if j < len(p) && p[j] == ']' {
				j++
			}
			for j < len(p) && p[j] != ']' {
				j++
			}
			if j >= len(p) {
				// An unclosed class is just a bracket.
				b.WriteString(`\[`)
				continue
			}
			class := p[i+1 : j]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// isBinary sniffs the head of a file for a NUL byte.
func isBinary(data []byte) bool {
	if len(data) > 8192 {
		data = data[:8192]
	}
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}
