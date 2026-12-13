package memory

import "testing"

func TestFrontMatter(t *testing.T) {
	note := "---\nticket: \ntitle: \"A title\"\nepic:   e1\nsession_implementer: abc\n---\n# x\nnot: this\n"
	for k, want := range map[string]string{"ticket": "", "title": "A title", "epic": "e1", "session_implementer": "abc", "not": "", "missing": ""} {
		if got := FrontMatter(note, k); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
	if got := FrontMatter("---\nepic: \"[[e1]]\"\n---\n", "epic"); got != "e1" {
		t.Errorf("a wikilink: %q", got)
	}
	if got := FrontMatter("# no front matter\ntitle: x\n", "title"); got != "" {
		t.Errorf("no front matter: got %q", got)
	}
}

func TestSectionFirstLine(t *testing.T) {
	note := "# t\n\n## Next step\n  \t\nGo on.\nmore\n## Log\n"
	if got := SectionFirstLine(note, "Next step"); got != "Go on." {
		t.Errorf("got %q", got)
	}
	auto := "## Next step\n\n<!-- auto:start: x -->\n- stage build\n<!-- auto:end -->\n"
	if got := SectionFirstLine(auto, "Next step"); got != "" {
		t.Errorf("generated block only: got %q", got)
	}
	if got := SectionFirstLine("## Context\nx\n", "Next step"); got != "" {
		t.Errorf("no section: got %q", got)
	}
}

func TestSetFrontMatter(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"replace", "---\na: 1\nk: old\n---\nk: body\n", "---\na: 1\nk: new\n---\nk: body\n"},
		{"add", "---\na: 1\n---\n# x\n", "---\na: 1\nk: new\n---\n# x\n"},
		{"twice", "---\nk: 1\nk: 2\n---\n", "---\nk: new\nk: new\n---\n"},
		{"no front matter", "# x\nk: 1\n", "# x\nk: 1\n"},
		{"not closed", "---\na: 1\n", "---\na: 1\n"},
		{"prefix only", "---\nkk: 1\n---\n", "---\nkk: 1\nk: new\n---\n"},
	} {
		if got := SetFrontMatter(c.in, "k", "new"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDelFrontMatter(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"drop", "---\na: 1\nk: old\n---\nk: body\n", "---\na: 1\n---\nk: body\n"},
		{"twice", "---\nk: 1\nk: 2\n---\n", "---\n---\n"},
		{"missing", "---\na: 1\n---\n", "---\na: 1\n---\n"},
		{"prefix only", "---\nkk: 1\n---\n", "---\nkk: 1\n---\n"},
		{"no front matter", "# x\nk: 1\n", "# x\nk: 1\n"},
	} {
		if got := DelFrontMatter(c.in, "k"); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
