package agent

import (
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Cases from slugify and agent_name_for (dotfiles task/lib.sh, task/epic.sh).
func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Ação de Teste":      "acao-de-teste",
		"  --Foo__Bar--  ":   "foo-bar",
		"repo#12":            "repo-12",
		"task-v2-herdr":      "task-v2-herdr",
		"Évaluer l'économie": "evaluer-l-economie",
		"":                   "",
		"a-very-long-title-that-goes-past-forty-bytes-here": "a-very-long-title-that-goes-past-forty-b",
		"abcdefghij abcdefghij abcdefghij abcdefg-hij":      "abcdefghij-abcdefghij-abcdefghij-abcdefg",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTaskName(t *testing.T) {
	cases := []struct {
		id, ticket string
		role       model.Role
		want       string
	}{
		{"task-v2-herdr", "", model.RoleImplementer, "ttask-v2-herdr-impl"},
		{"6424-x", "6424", model.RoleReviewer, "t6424-rev"},
		{"x", "KeveenMenezes/baton#12", model.RoleTester, "tbaton-12-test"},
		{"a-very-long-task-id-past-24-bytes", "", model.RoleImplementer, "ta-very-long-task-id-past-impl"},
	}
	for _, c := range cases {
		if got := TaskName(c.id, c.ticket, c.role); got != c.want {
			t.Errorf("TaskName(%q, %q, %s) = %q, want %q", c.id, c.ticket, c.role, got, c.want)
		}
	}
}

func TestEpicName(t *testing.T) {
	for _, c := range []struct{ id, ref, want string }{
		{"261206-environment", "", "e261206-environment-ctl"},
		{"261206-environment", "-", "e261206-environment-ctl"},
		{"x", "acme/infra#7", "einfra-7-ctl"},
		{"x", "Acme/Projeto 9876", "eprojeto-9876-ctl"},
	} {
		if got := EpicName(c.id, c.ref); got != c.want {
			t.Errorf("EpicName(%q, %q) = %q, want %q", c.id, c.ref, got, c.want)
		}
	}
}
