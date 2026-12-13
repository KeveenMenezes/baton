package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// board is a fake Azure Boards: work item 120 (New, nobody), 121 (Active, bob), connectionData, wiql, create.
type board struct {
	mu    sync.Mutex
	calls []string
	auth  []string
}

func (b *board) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	b.calls = append(b.calls, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Content-Type")+" "+string(body))
	b.auth = append(b.auth, r.Header.Get("Authorization"))
	b.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/org/_apis/connectionData":
		_, _ = io.WriteString(w, `{"authenticatedUser":{"properties":{"Account":{"$type":"System.String","$value":"me@example.com"}}}}`)
	case p == "/org/My Proj/_apis/wit/workitems/120":
		if r.Method == "PATCH" {
			_, _ = io.WriteString(w, `{"id":120,"fields":{"System.State":"Active"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":120,"fields":{"System.State":"New"}}`)
	case strings.HasSuffix(p, "/_apis/wit/workitems/122"):
		_, _ = io.WriteString(w, `{"id":122,"fields":{"System.WorkItemType":"User Story","System.Title":"Fix it","System.State":"Active"},`+
			`"relations":[{"rel":"ArtifactLink","url":"vstfs:///x"},{"rel":"System.LinkTypes.Hierarchy-Reverse","url":"https://x/_apis/wit/workItems/90"}]}`)
	case strings.HasSuffix(p, "/_apis/wit/workitems/121"):
		_, _ = io.WriteString(w, `{"id":121,"fields":{"System.State":"Active","System.AssignedTo":{"uniqueName":"bob@example.com"}}}`)
	case strings.HasSuffix(p, "/_apis/wit/workitems/404"):
		w.WriteHeader(404)
		_, _ = io.WriteString(w, `{"message":"TF401232: Work item 404 does not exist."}`)
	case strings.HasSuffix(p, "/_apis/wit/workitems"):
		_, _ = io.WriteString(w, `{"count":1,"value":[{"id":120,"fields":{"System.Title":"Fix <it>","System.State":"New"},"url":"https://x/120"}]}`)
	case strings.HasSuffix(p, "/_apis/wit/wiql"):
		_, _ = io.WriteString(w, `{"workItems":[{"id":120},{"id":121}]}`)
	case strings.HasSuffix(p, "/_apis/wit/workitems/$User Story"):
		_, _ = io.WriteString(w, `{"id":130}`)
	default:
		w.WriteHeader(500)
	}
}

func fake(t *testing.T) (*Azure, *board, *bytes.Buffer) {
	t.Helper()
	b := &board{}
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	az, _ := filepath.Abs("testdata/az")
	var warn bytes.Buffer
	return &Azure{Org: srv.URL + "/org/", Project: "My Proj", Az: az, Client: srv.Client(), Warn: &warn}, b, &warn
}

// Ported from the e2e checks of ado_start (dotfiles task/tests/e2e.sh).
func TestStart(t *testing.T) {
	a, b, _ := fake(t)
	st, err := a.Start(context.Background(), "120", nil)
	if err != nil || st.State != "Active" || strings.Join(st.Done, ",") != "assigned to me" {
		t.Fatalf("%+v %v", st, err)
	}
	last := b.calls[len(b.calls)-1]
	want := `PATCH /org/My%20Proj/_apis/wit/workitems/120?api-version=7.1 application/json-patch+json ` +
		`[{"op":"add","path":"/fields/System.AssignedTo","value":"me@example.com"},{"op":"add","path":"/fields/System.State","value":"Active"}]`
	if last != want {
		t.Errorf("patch:\n got %s\nwant %s", last, want)
	}
	for _, h := range b.auth {
		if h != "Bearer tok-123" {
			t.Errorf("auth header %q", h)
		}
	}

	a, b, _ = fake(t)
	st, err = a.Start(context.Background(), "AB#121", nil)
	if err != nil || st.State != "Active" || len(st.Done) != 0 || strings.HasPrefix(b.calls[len(b.calls)-1], "PATCH") {
		t.Errorf("already started: %+v %v %v", st, err, b.calls)
	}
}

func TestHTTPErrors(t *testing.T) {
	a, _, warn := fake(t)
	if _, err := a.Start(context.Background(), "404", nil); !errors.Is(err, ErrWarned) {
		t.Fatalf("404: %v, want ErrWarned", err)
	}
	if !strings.Contains(warn.String(), "/org/My%20Proj/_apis/wit/workitems/404: HTTP 404 TF401232: Work item 404 does not exist.") {
		t.Errorf("warn %q", warn.String())
	}
	if _, err := a.Start(context.Background(), "x1", nil); err == nil || err.Error() != "not a work item id: x1" {
		t.Errorf("bad id: %v", err)
	}

	a, _, _ = fake(t)
	t.Setenv("FAKE_AZ_FAIL", "1")
	if _, err := a.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "no token from az") {
		t.Errorf("no token: %v", err)
	}
}

func TestConfig(t *testing.T) {
	d := t.TempDir()
	_ = os.MkdirAll(filepath.Join(d, "azuredevops"), 0o755)
	_ = os.WriteFile(filepath.Join(d, "azuredevops", "config"), []byte("[defaults]\norganization = https://dev.azure.com/acme/\nproject=Big Proj\n"), 0o644)
	a := &Azure{ConfigDir: d}
	if err := a.Config(); err != nil || a.Org != "https://dev.azure.com/acme" || a.Project != "Big Proj" {
		t.Errorf("%q %q %v", a.Org, a.Project, err)
	}
	if u := a.URL("wit/wiql?$top=200"); u != "https://dev.azure.com/acme/Big%20Proj/_apis/wit/wiql?$top=200&api-version=7.1" {
		t.Errorf("url %s", u)
	}
	if err := (&Azure{ConfigDir: t.TempDir()}).Config(); err == nil || !strings.HasPrefix(err.Error(), "Azure DevOps: set TASK_ADO_ORG") {
		t.Errorf("no config: %v", err)
	}
}

func TestReadAndCreate(t *testing.T) {
	ctx := context.Background()
	a, b, _ := fake(t)
	if ids, err := a.WIQL(ctx, "SELECT [System.Id] FROM workitems"); err != nil || strings.Join(ids, ",") != "120,121" {
		t.Errorf("wiql %v %v", ids, err)
	}
	if !strings.Contains(b.calls[len(b.calls)-1], `POST /org/My%20Proj/_apis/wit/wiql?$top=200&api-version=7.1 application/json {"query":"SELECT [System.Id] FROM workitems"}`) {
		t.Errorf("wiql call %s", b.calls[len(b.calls)-1])
	}
	it, err := a.Item(ctx, "AB#120")
	if err != nil || it.Title != "Fix <it>" || it.State != "New" || it.Ref != "AB#120" || it.URL != "https://x/120" {
		t.Errorf("item %+v %v", it, err)
	}
	if out, err := a.Items(ctx, "", ""); err != nil || string(out) != `{"value": []}` {
		t.Errorf("no ids %s %v", out, err)
	}
	id, err := a.Create(ctx, "User Story", "Fix <it>", `a "b" & c`, "99")
	if err != nil || id != "130" {
		t.Fatalf("create %q %v", id, err)
	}
	c := b.calls[len(b.calls)-1]
	_, body, _ := strings.Cut(c, "application/json-patch+json ")
	var ops []op
	if err := json.Unmarshal([]byte(body), &ops); err != nil || len(ops) != 4 || ops[0].Value != "Fix <it>" ||
		ops[2].Value != "a &quot;b&quot; &amp; c" || !strings.Contains(c, "/wit/workitems/$User%20Story?api-version=7.1") {
		t.Errorf("create call %s", c)
	}
	if rel, _ := ops[3].Value.(map[string]any); rel["url"] != a.Org+"/_apis/wit/workItems/99" {
		t.Errorf("parent %v", ops[3].Value)
	}
}

// With TASK_CURL the token goes in curl's config on stdin, never in its arguments.
func TestCurlTokenOnStdin(t *testing.T) {
	curl, _ := filepath.Abs("testdata/curl")
	az, _ := filepath.Abs("testdata/az")
	log := filepath.Join(t.TempDir(), "curl.log")
	t.Setenv("FAKE_CURL_LOG", log)
	a := &Azure{Org: "https://dev.azure.example/org", Project: "Proj", Az: az, Curl: curl, me: "me@example.com"}
	out, err := a.HTTP(context.Background(), "PATCH", "wit/workitems/120", `[{"op":"add"}]`, "application/json-patch+json")
	if err != nil || string(out) != `{"fields":{"System.State":"Active"}}` {
		t.Fatalf("%s %v", out, err)
	}
	b, _ := os.ReadFile(log)
	l := string(b)
	if !strings.Contains(l, `stdin=header = "Authorization: Bearer tok-123"`) {
		t.Errorf("token not on stdin: %s", l)
	}
	args := strings.ReplaceAll(l, `stdin=header = "Authorization: Bearer tok-123"`, "")
	if strings.Contains(args, "tok-123") {
		t.Errorf("token in the arguments: %s", l)
	}
	for _, want := range []string{"arg=-X\narg=PATCH", "arg=--data-binary\narg=[{\"op\":\"add\"}]", "arg=https://dev.azure.example/org/Proj/_apis/wit/workitems/120?api-version=7.1"} {
		if !strings.Contains(l, want) {
			t.Errorf("curl log lacks %q: %s", want, l)
		}
	}
}
