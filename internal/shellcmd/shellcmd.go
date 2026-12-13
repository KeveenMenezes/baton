// Package shellcmd reads a shell command line an agent ran (Claude Code's Bash tool) and its output, for the Log
// lines the PostToolUse hook writes: a git push, a gh pr create, a green test run. Text that only mentions a
// command (inside quotes, a heredoc's body) does not count: Mask hides it first. Pure: strings in, strings out.
// Ported from post-tool.sh (dotfiles task/hooks).
package shellcmd

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The separators and quotes Mask hides, and what each becomes (post-tool.sh's perl tr).
var (
	maskR   = strings.NewReplacer(";", "\x1a", "&", "\x1b", "|", "\x1c", "(", "\x1d", "\n", "\x1e", "'", "\x1f", `"`, "\x19")
	unmaskR = strings.NewReplacer("\x1a", ";", "\x1b", "&", "\x1c", "|", "\x1d", "(", "\x1e", "\n", "\x1f", "'", "\x19", `"`)
	heredoc = regexp.MustCompile(`<<-?[ \t]*(['"]?)(\w+)`)
	quoted  = regexp.MustCompile(`(?s)'[^']*'|"(?:[^"\\]|\\.)*"`)
)

// Mask turns the separators (; & | ( and newlines) inside quotes and heredoc bodies, and the quotes in a heredoc
// body, into control characters, so only what runs is in command position. Ported from mask (post-tool.sh).
func Mask(cmd string) string {
	var b strings.Builder
	for i := 0; i < len(cmd); {
		m := heredoc.FindStringSubmatchIndex(cmd[i:])
		if m == nil {
			b.WriteString(cmd[i:])
			break
		}
		start, q, word := i+m[0], cmd[i+m[2]:i+m[3]], cmd[i+m[4]:i+m[5]]
		after := i + m[1]
		if q != "" && !strings.HasPrefix(cmd[after:], q) { // an opening quote must close right after the word
			b.WriteString(cmd[i : start+1])
			i = start + 1
			continue
		}
		after += len(q)
		nl := strings.IndexByte(cmd[after:], '\n')
		end := -1
		if nl >= 0 {
			end = bodyEnd(cmd, after+nl, word)
		}
		if end < 0 {
			b.WriteString(cmd[i : start+1])
			i = start + 1
			continue
		}
		b.WriteString(cmd[i : after+nl])
		b.WriteString(maskR.Replace(cmd[after+nl : end]))
		i = end
	}
	return quoted.ReplaceAllStringFunc(b.String(), maskR.Replace)
}

// bodyEnd is where a heredoc whose first line ends at nl ends: after the first later line that is only the word
// (blanks around it), with at least one line break between (perl's \n.*?\n[ \t]*WORD[ \t]*(?=\n|\z)); -1 if none.
func bodyEnd(cmd string, nl int, word string) int {
	for j := nl + 1; j < len(cmd); j++ {
		if cmd[j] != '\n' {
			continue
		}
		k := j + 1
		for k < len(cmd) && (cmd[k] == ' ' || cmd[k] == '\t') {
			k++
		}
		if !strings.HasPrefix(cmd[k:], word) {
			continue
		}
		k += len(word)
		for k < len(cmd) && (cmd[k] == ' ' || cmd[k] == '\t') {
			k++
		}
		if k == len(cmd) || cmd[k] == '\n' {
			return k
		}
	}
	return -1
}

// Unmask turns Mask's control characters back.
func Unmask(s string) string { return unmaskR.Replace(s) }

const (
	pos     = `(^|[;&|(]|\n)[[:space:]]*`
	toolPat = `((npm|pnpm|yarn|bun)([[:space:]]+run)?[[:space:]]+test|(python3?[[:space:]]+-m[[:space:]]+)?pytest|go[[:space:]]+test|cargo[[:space:]]+test|dotnet[[:space:]]+test|(bundle[[:space:]]+exec[[:space:]]+)?rspec|(npx[[:space:]]+)?(jest|vitest)|make[[:space:]]+(test|check)|(bash[[:space:]]+)?[^[:space:];&|]*(e2e|unit)\.sh)([[:space:]]|$)`
	vars    = `([A-Z_][A-Z0-9_]*=[^[:space:]]*[[:space:]]+)*`
)

var (
	pushRx   = regexp.MustCompile(pos + `git([[:space:]]+-C[[:space:]]+[^[:space:]]+)?[[:space:]]+push([[:space:]]|$)`)
	dryRx    = regexp.MustCompile(`push[^;&|]*(--dry-run|[[:space:]]-n([[:space:]]|$))`)
	prRx     = regexp.MustCompile(pos + `gh[[:space:]]+pr[[:space:]]+create`)
	urlRx    = regexp.MustCompile(`https://[^[:space:]]+/pull/[0-9]+`)
	testRx   = regexp.MustCompile(pos + vars + toolPat)
	failRx   = regexp.MustCompile(`(?m)(^|[[:space:]])(FAIL|FAILED)([[:space:]:]|$)|(^|[^0-9])[1-9][0-9]* (failed|failing|failures?)|^not ok|--- FAIL|Failed: *[1-9]`)
	runRx    = regexp.MustCompile(`(?:^|\()[[:space:]]*((?:[A-Z_][A-Z0-9_]*=[^[:space:]]*[[:space:]]+)*` + toolPat + `.*)`)
	redirRx  = regexp.MustCompile(`[[:space:]]+[0-9]*>+[^[:space:]]*`)
	trailRx  = regexp.MustCompile(`[[:space:])]+$`)
	spacesRx = regexp.MustCompile(`[[:space:]]+`)
	gitCRx   = regexp.MustCompile(`git[[:space:]]+-C[[:space:]]+([^[:space:];&|]+)`)
	cdRx     = regexp.MustCompile(`^[[:space:]]*cd[[:space:]]+([^[:space:];&|]+)`)
)

// Push says whether the command pushed something: git push in command position, not a dry run, and its output
// not "Everything up-to-date".
func Push(cmd, out string) bool {
	m := Mask(cmd)
	return pushRx.MatchString(m) && !dryRx.MatchString(m) && !strings.Contains(out, "Everything up-to-date")
}

// PR is the URL of the pull request a gh pr create opened (the last one its output shows; "" when none).
func PR(cmd, out string) string {
	if !prRx.MatchString(Mask(cmd)) {
		return ""
	}
	u := urlRx.FindAllString(out, -1)
	if len(u) == 0 {
		return ""
	}
	return u[len(u)-1]
}

// Test is the test run of a command whose output shows no failure (a `… | tail` exits 0 on red tests): the segment
// that runs the tests, from the test command on (its variables included, its redirections dropped), at most 100
// characters; ok false when the command runs no tests or they failed.
func Test(cmd, out string) (run string, ok bool) {
	m := Mask(cmd)
	if !testRx.MatchString(m) || failRx.MatchString(out) {
		return "", false
	}
	for _, l := range strings.FieldsFunc(m, func(r rune) bool { return r == ';' || r == '&' || r == '|' || r == '\n' }) {
		s := runRx.FindStringSubmatch(l + "\n")
		if s == nil {
			continue
		}
		lines := strings.Split(Unmask(s[1]), "\n")
		for i, x := range lines {
			lines[i] = trailRx.ReplaceAllString(redirRx.ReplaceAllString(x, ""), "")
		}
		run = spacesRx.ReplaceAllString(strings.Join(lines, "\n")+"\n", " ")
		break
	}
	if run == "" { // never a line without its command
		run, _, _ = strings.Cut(cmd, "\n")
	}
	return cut(run, 100), true
}

// cut keeps the first n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Dir is the folder the command ran its git in: `git -C <dir>` or a leading `cd <dir>`, quotes dropped, ~ the
// home, relative to cwd; else cwd. Ported from repo_of (post-tool.sh); the caller finds the repository above it.
func Dir(cmd, cwd, home string) string {
	m := gitCRx.FindStringSubmatch(cmd)
	if m == nil {
		m = cdRx.FindStringSubmatch(cmd)
	}
	if m == nil {
		return cwd
	}
	d := strings.NewReplacer(`"`, "", "'", "").Replace(m[1])
	if strings.HasPrefix(d, "~") {
		d = home + d[1:]
	}
	if !filepath.IsAbs(d) {
		d = cwd + "/" + d
	}
	return d
}
