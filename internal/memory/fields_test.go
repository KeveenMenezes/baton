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
		{"twice: one key left", "---\nk: 1\nk: 2\n---\n", "---\nk: new\n---\n"},
		{"bare (Obsidian's empty value)", "---\nk:\na: 1\n---\n", "---\nk: new\na: 1\n---\n"},
		{"block list", "---\nk:\n  - x\n- y\na: 1\n---\n", "---\nk: new\na: 1\n---\n"},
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

func TestTaskStatusAndStage(t *testing.T) {
	fm := func(lines string) string { return "---\ntitle: \"x\"\n" + lines + "---\n# x\n" }
	cases := []struct {
		name, text, state, status, stage string
		open                             bool
	}{
		{"old active", fm("status: active\n"), "check", "active", "check", true},
		{"old ativa", fm("status: ativa\n"), "", "ativa", "", true},
		{"old done", fm("status: done\n"), "ship", "done", "done", false},
		{"old closed discarded", fm("status: closed\nclosed: 2026-12-01\n"), "discarded", "closed", "discarded", false},
		{"old encerrada", fm("status: encerrada\n"), "", "encerrada", "done", false},
		{"new build", fm("stage: build\n"), "ship", "active", "build", true},
		{"new none", fm("stage: \"\"\n"), "build", "active", "", true},
		{"new bare key", fm("stage:\n"), "build", "active", "", true},
		{"new paused parked", fm("stage: paused\nparked: 2026-12-13 10:00\n"), "", "active", "paused", true},
		{"new done", fm("stage: done\n"), "", "done", "done", false},
		{"new discarded", fm("stage: discarded\n"), "", "done", "discarded", false},
		{"new closed", fm("stage: done\nclosed: 2026-12-13\n"), "", "closed", "done", false},
		{"no front matter", "# x\nstage: build\n", "check", "", "check", false},
	}
	for _, c := range cases {
		if got := TaskStatus(c.text); got != c.status {
			t.Errorf("%s: TaskStatus %q, want %q", c.name, got, c.status)
		}
		if got := TaskStage(c.text, c.state); got != c.stage {
			t.Errorf("%s: TaskStage %q, want %q", c.name, got, c.stage)
		}
		if got := OpenTask(c.text); got != c.open {
			t.Errorf("%s: OpenTask %v, want %v", c.name, got, c.open)
		}
	}
}

func TestSetTaskStage(t *testing.T) {
	cases := []struct{ name, in, stage, want string }{
		{"status line becomes the stage, in place", "---\nticket: 1\nstatus: active\nepic: e\n---\n# x\n", "build",
			"---\nticket: 1\nstage: build\nepic: e\n---\n# x\n"},
		{"an empty stage is quoted", "---\nstatus: active\n---\n", "", "---\nstage: \"\"\n---\n"},
		{"stage replaced, a leftover status dropped", "---\nstage: build\nstatus: active\n---\n", "check", "---\nstage: check\n---\n"},
		{"added before the end", "---\ntitle: x\n---\n", "ship", "---\ntitle: x\nstage: ship\n---\n"},
		{"no front matter: unchanged", "# x\n", "build", "# x\n"},
	}
	for _, c := range cases {
		if got := SetTaskStage(c.in, c.stage); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
	if HasFrontMatterBlock("---\ntitle: x\n") || !HasFrontMatterBlock("---\n---\n") {
		t.Error("HasFrontMatterBlock wants the closing line")
	}
}
