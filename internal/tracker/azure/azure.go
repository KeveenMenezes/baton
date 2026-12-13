// Package azure is the tracker adapter for Azure Boards: the REST API with the token of `az login` (the folder's
// account, via direnv). The token lives only in this process's memory and goes in a request header; with Curl set
// (TASK_CURL, the bash tests' fake) it reaches curl through stdin, never the command line.
// Ported from ado.sh (dotfiles task/ado.sh).
package azure

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// Resource is Azure DevOps, for az account get-access-token.
const Resource = "499b84ac-1321-427f-aa17-267ca6975798"

const apiVersion = "api-version=7.1"

// Azure talks to one organization and project.
type Azure struct {
	Org, Project string // TASK_ADO_ORG / TASK_ADO_PROJECT, else the `az devops configure` defaults
	ConfigDir    string // AZURE_CONFIG_DIR, else ~/.azure
	Az           string // TASK_AZ, else az
	Curl         string // TASK_CURL: requests go through this curl; "" means Go's HTTP client
	Client       *http.Client
	Warn         io.Writer // where the bash warn lines go (stderr)
	token, me    string
}

var _ tracker.Tracker = (*Azure)(nil)

// ErrWarned marks an error already told on Warn (the bash ado_http's warn): the caller only sets the exit code.
var ErrWarned = errors.New("warned")

func (a *Azure) warn(format string, v ...any) {
	if a.Warn != nil {
		fmt.Fprintf(a.Warn, "\033[38;2;255;192;102m!\033[0m "+format+"\n", v...)
	}
}

var fsRx = regexp.MustCompile(` *= *`)

// Config fills Org and Project from the az devops defaults when they are not set.
// Ported from ado_config.
func (a *Azure) Config() error {
	if a.Org == "" || a.Project == "" {
		b, _ := os.ReadFile(filepath.Join(a.ConfigDir, "azuredevops", "config"))
		get := func(k string) string { // awk -F' *= *' '$1 == k {print $2; exit}'
			sc := bufio.NewScanner(bytes.NewReader(b))
			for sc.Scan() {
				f := fsRx.Split(sc.Text(), -1)
				if f[0] == k {
					if len(f) > 1 {
						return f[1]
					}
					return ""
				}
			}
			return ""
		}
		if a.Org == "" {
			a.Org = get("organization")
		}
		if a.Project == "" {
			a.Project = get("project")
		}
	}
	a.Org = strings.TrimSuffix(a.Org, "/")
	if a.Org == "" || a.Project == "" {
		return errors.New("Azure DevOps: set TASK_ADO_ORG and TASK_ADO_PROJECT (or: az devops configure -d organization=URL project=NAME)")
	}
	return nil
}

// Token gets the access token from az once.
// Ported from ado_token.
func (a *Azure) Token(ctx context.Context) error {
	if a.token != "" {
		return nil
	}
	az := a.Az
	if az == "" {
		az = "az"
	}
	out, err := exec.CommandContext(ctx, az, "account", "get-access-token", "--resource", Resource,
		"--query", "accessToken", "-o", "tsv").Output()
	if err == nil {
		a.token = strings.TrimRight(string(out), "\n")
	}
	if a.token == "" {
		return errors.New("Azure: no token from az (az login in this folder's account)")
	}
	return nil
}

// uri is jq's @uri: everything but A-Z a-z 0-9 - _ . ~ percent-encoded.
func uri(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.IndexByte("-_.~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// URL is the full URL of a path in the project's _apis, with the api-version; a full URL goes as it is.
// Ported from ado_url.
func (a *Azure) URL(p string) string {
	if strings.HasPrefix(p, "http") {
		return p
	}
	p = a.Org + "/" + uri(a.Project) + "/_apis/" + p
	if !strings.Contains(p, "api-version=") {
		if strings.Contains(p, "?") {
			p += "&" + apiVersion
		} else {
			p += "?" + apiVersion
		}
	}
	return p
}

// HTTP sends one request (body "" sends none; ct "" is application/json) and returns the answer; an HTTP error
// or no answer is warned and returned.
// Ported from ado_http.
func (a *Azure) HTTP(ctx context.Context, method, path, body, ct string) ([]byte, error) {
	if err := a.Config(); err != nil {
		return nil, err
	}
	if err := a.Token(ctx); err != nil {
		return nil, err
	}
	if ct == "" {
		ct = "application/json"
	}
	u := a.URL(path)
	short, _, _ := strings.Cut(u, "?")
	var out []byte
	var code int
	var err error
	if a.Curl != "" {
		out, code, err = a.curl(ctx, method, u, body, ct)
	} else {
		out, code, err = a.do(ctx, method, u, body, ct)
	}
	if err != nil {
		a.warn("Azure %s %s: no answer", method, short)
		return nil, fmt.Errorf("%w: Azure %s %s: no answer", ErrWarned, method, short)
	}
	if code >= 400 || code <= 0 {
		var m struct {
			Message any `json:"message"`
		}
		msg := ""
		if json.Unmarshal(out, &m) == nil {
			if s, ok := m.Message.(string); ok {
				msg = s
			}
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		a.warn("Azure %s %s: HTTP %d %s", method, short, code, msg)
		return nil, fmt.Errorf("%w: Azure %s %s: HTTP %d", ErrWarned, method, short, code)
	}
	return out, nil
}

func (a *Azure) do(ctx context.Context, method, u, body, ct string) ([]byte, int, error) {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Authorization", "Bearer "+a.token)
	c := a.Client
	if c == nil {
		c = http.DefaultClient
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = res.Body.Close() }()
	out, err := io.ReadAll(res.Body)
	return out, res.StatusCode, err
}

// curl: the token goes in a config read from stdin; the HTTP code comes on the last line (-w '\n%{http_code}').
func (a *Azure) curl(ctx context.Context, method, u, body, ct string) ([]byte, int, error) {
	args := []string{"--config", "-", "-sS", "-X", method, "-w", `\n%{http_code}`, "-H", "Accept: application/json", "-H", "Content-Type: " + ct}
	if body != "" {
		args = append(args, "--data-binary", body)
	}
	c := exec.CommandContext(ctx, a.Curl, append(args, u)...)
	c.Stdin = strings.NewReader(fmt.Sprintf("header = \"Authorization: Bearer %s\"\n", a.token))
	c.Stderr = a.Warn
	out, err := c.Output()
	if err != nil {
		return nil, 0, err
	}
	s := strings.TrimRight(string(out), "\n")
	i := strings.LastIndexByte(s, '\n')
	code, err := strconv.Atoi(s[i+1:])
	if err != nil {
		code = -1
	}
	if i < 0 {
		return nil, code, nil
	}
	return []byte(s[:i]), code, nil
}

// Me is the signed-in user (what System.AssignedTo takes).
// Ported from ado_me.
func (a *Azure) Me(ctx context.Context) (string, error) {
	if a.me != "" {
		return a.me, nil
	}
	if err := a.Config(); err != nil {
		return "", err
	}
	if err := a.Token(ctx); err != nil {
		return "", err
	}
	out, err := a.HTTP(ctx, "GET", a.Org+"/_apis/connectionData", "", "")
	if err == nil {
		var v struct {
			AuthenticatedUser struct {
				Properties struct {
					Account map[string]any
				}
			}
		}
		if json.Unmarshal(out, &v) == nil {
			if s, ok := v.AuthenticatedUser.Properties.Account["$value"].(string); ok {
				a.me = s
			}
		}
	}
	if a.me == "" {
		return "", errors.New("Azure: could not tell who is signed in")
	}
	return a.me, nil
}

// compact is jq -c: no spaces, no HTML escaping.
func compact(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimRight(b.String(), "\n")
}

// WIQL runs a query and returns the ids of what it found (at most 200).
// Ported from ado_wiql.
func (a *Azure) WIQL(ctx context.Context, q string) ([]string, error) {
	out, err := a.HTTP(ctx, "POST", "wit/wiql?$top=200", compact(map[string]string{"query": q}), "")
	if err != nil {
		return nil, err
	}
	var v struct {
		WorkItems []struct {
			ID json.Number `json:"id"`
		} `json:"workItems"`
	}
	d := json.NewDecoder(bytes.NewReader(out))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		return nil, fmt.Errorf("Azure wiql: %w", err)
	}
	ids := make([]string, 0, len(v.WorkItems))
	for _, w := range v.WorkItems {
		ids = append(ids, w.ID.String())
	}
	return ids, nil
}

// DefaultFields are the fields Items reads when none are given.
const DefaultFields = "System.Id,System.WorkItemType,System.Title,System.State,System.AssignedTo,System.ChangedDate"

// Items is the answer as it comes ({value: [...]}) for ids "id,id…" (at most 200).
// Ported from ado_items.
func (a *Azure) Items(ctx context.Context, ids, fields string) ([]byte, error) {
	if fields == "" {
		fields = DefaultFields
	}
	if ids == "" {
		return []byte(`{"value": []}`), nil
	}
	return a.HTTP(ctx, "GET", "wit/workitems?ids="+ids+"&fields="+fields, "", "")
}

type op struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// html is jq's @html.
var html = strings.NewReplacer("<", "&lt;", ">", "&gt;", "&", "&amp;", "'", "&#39;", `"`, "&quot;")

// Create makes a work item assigned to me and returns its id.
// Ported from ado_create.
func (a *Azure) Create(ctx context.Context, typ, title, desc, parent string) (string, error) {
	me, err := a.Me(ctx)
	if err != nil {
		return "", err
	}
	ops := []op{{"add", "/fields/System.Title", title}, {"add", "/fields/System.AssignedTo", me}}
	if desc != "" {
		ops = append(ops, op{"add", "/fields/System.Description", html.Replace(desc)})
	}
	if parent != "" {
		ops = append(ops, op{"add", "/relations/-", map[string]string{
			"rel": "System.LinkTypes.Hierarchy-Reverse", "url": a.Org + "/_apis/wit/workItems/" + parent}})
	}
	out, err := a.HTTP(ctx, "POST", "wit/workitems/$"+uri(typ), compact(ops), "application/json-patch+json")
	if err != nil {
		return "", err
	}
	var v struct {
		ID json.Number `json:"id"`
	}
	d := json.NewDecoder(bytes.NewReader(out))
	d.UseNumber()
	if d.Decode(&v) != nil || v.ID == "" {
		return "", errors.New("Azure: the new work item has no id")
	}
	return v.ID.String(), nil
}

var startRx = regexp.MustCompile(`(?i)^(new|ready|proposed|to do)$`)

type fields struct {
	Fields map[string]any `json:"fields"`
}

func (f fields) str(k string) string {
	s, _ := f.Fields[k].(string)
	return s
}

// workItem strips AB#.
func workItem(ref string) (string, error) {
	id := strings.TrimPrefix(ref, "AB#")
	if !tracker.IsWorkItem(id) {
		return "", fmt.Errorf("not a work item id: %s", ref)
	}
	return id, nil
}

// Start implements tracker.Tracker: assigns it to me if nobody has it and moves New/Ready to Active; State is the
// state after.
// Ported from ado_start.
func (a *Azure) Start(ctx context.Context, ref string, _ []string) (tracker.Started, error) {
	var st tracker.Started
	id, err := workItem(ref)
	if err != nil {
		return st, err
	}
	me, err := a.Me(ctx)
	if err != nil {
		return st, err
	}
	out, err := a.HTTP(ctx, "GET", "wit/workitems/"+id+"?fields=System.State,System.AssignedTo", "", "")
	if err != nil {
		return st, err
	}
	var cur fields
	if err := json.Unmarshal(out, &cur); err != nil {
		return st, fmt.Errorf("Azure: work item %s: %w", id, err)
	}
	state := cur.str("System.State")
	who := ""
	if m, ok := cur.Fields["System.AssignedTo"].(map[string]any); ok {
		who, _ = m["uniqueName"].(string)
	}
	var ops []op
	if who == "" {
		ops = append(ops, op{"add", "/fields/System.AssignedTo", me})
		st.Done = append(st.Done, "assigned to me")
	}
	if startRx.MatchString(state) {
		ops = append(ops, op{"add", "/fields/System.State", "Active"})
	}
	if len(ops) == 0 {
		st.State = state
		return st, nil
	}
	out, err = a.HTTP(ctx, "PATCH", "wit/workitems/"+id, compact(ops), "application/json-patch+json")
	if err != nil {
		return tracker.Started{}, err
	}
	var after fields
	_ = json.Unmarshal(out, &after)
	st.State = after.str("System.State")
	if st.State == "" {
		st.State = "null" // jq -r of a missing field
	}
	return st, nil
}

// Item implements tracker.Tracker.
func (a *Azure) Item(ctx context.Context, ref string) (tracker.Item, error) {
	id, err := workItem(ref)
	if err != nil {
		return tracker.Item{}, err
	}
	out, err := a.Items(ctx, id, "System.Title,System.State")
	if err != nil {
		return tracker.Item{}, err
	}
	var v struct {
		Value []struct {
			fields
			URL string `json:"url"`
		} `json:"value"`
	}
	if err := json.Unmarshal(out, &v); err != nil || len(v.Value) == 0 {
		return tracker.Item{}, fmt.Errorf("work item not found: %s", id)
	}
	w := v.Value[0]
	return tracker.Item{Ref: "AB#" + id, Title: w.str("System.Title"), State: w.str("System.State"), URL: w.URL}, nil
}
