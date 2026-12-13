package memory

import "testing"

func TestFrontMatter(t *testing.T) {
	note := "---\nticket: \ntitle: \"A title\"\nepic:   e1\nsession_implementer: abc\n---\n# x\nnot: this\n"
	for k, want := range map[string]string{"ticket": "", "title": "A title", "epic": "e1", "session_implementer": "abc", "not": "", "missing": ""} {
		if got := FrontMatter(note, k); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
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
