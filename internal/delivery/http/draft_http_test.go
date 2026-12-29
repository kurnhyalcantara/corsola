package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kurnhyalcantara/kingler/pkg/authuser"
	"github.com/kurnhyalcantara/kingler/pkg/errcatalog"
	"github.com/kurnhyalcantara/kingler/pkg/httpapi"

	"github.com/kurnhyalcantara/corsola/internal/domain"
	"github.com/kurnhyalcantara/corsola/internal/repository"
	"github.com/kurnhyalcantara/corsola/internal/usecase"
)

const (
	maker     = `{"identity_id":"maker","aud":["bank-admin"]}`
	other     = `{"identity_id":"other","aud":["bank-admin"]}`
	corporate = `{"identity_id":"maker","aud":["corporate-portal"]}`
	unknownID = "01890000-0000-7000-8000-000000000000"
	partial   = `{"request_type":"REGISTER_CORPORATE","payload":{"corporate":{"company_code":"ACME01"}}}`
)

type (
	fakeCatalog   struct{}
	fakeDrafts    map[string]domain.Draft
	fakeAuthority struct {
		decision repository.PermissionDecision
		err      error
	}

	response struct {
		Code   string         `json:"code"`
		Detail string         `json:"detail"`
		Data   map[string]any `json:"data"`
	}
)

func (fakeCatalog) Resolve(_ context.Context, _, feature string) errcatalog.Message {
	return errcatalog.Message{Detail: feature}
}

func (f fakeDrafts) Create(_ context.Context, d domain.Draft) error {
	f[d.ID] = d
	return nil
}

func (f fakeDrafts) Get(_ context.Context, id, makerID string) (domain.Draft, error) {
	d, ok := f[id]
	if !ok || d.MakerID != makerID {
		return domain.Draft{}, domain.ErrDraftNotFound
	}
	return d, nil
}

func (f fakeDrafts) List(_ context.Context, makerID string, _, _ int) (drafts []domain.Draft, total int, err error) {
	for _, d := range f {
		if d.MakerID == makerID {
			drafts = append(drafts, d)
		}
	}
	return drafts, len(drafts), nil
}

func (f fakeDrafts) Update(ctx context.Context, d domain.Draft) error { return f.Create(ctx, d) }

func (f fakeDrafts) Delete(ctx context.Context, id, makerID string) error {
	_, err := f.Get(ctx, id, makerID)
	if err != nil {
		return err
	}
	delete(f, id)
	return nil
}

func (fakeDrafts) DeleteUnchangedSince(context.Context, time.Time, int) (deleted int, err error) {
	return
}

func (f fakeAuthority) CheckPermission(context.Context, repository.PermissionCheck) (repository.PermissionDecision, error) {
	return f.decision, f.err
}

func newServer(authority fakeAuthority) http.Handler {
	log := slog.New(slog.DiscardHandler)
	rd := httpapi.NewRenderer(fakeCatalog{}, "", log)
	router := httpapi.NewRouter(rd, log)
	NewDraftHandler(usecase.NewDraftUsecase(usecase.DraftDeps{
		Drafts: fakeDrafts{}, Authority: authority, Log: log,
	})).Register(router, rd)
	return router
}

func allowed() http.Handler {
	return newServer(fakeAuthority{decision: repository.PermissionDecision{Allowed: true}})
}

func call(t *testing.T, server http.Handler, user, method, path, body string) (status int, resp response) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, draftsPath+path, strings.NewReader(body))
	if user != "" {
		req.Header.Set(authuser.Header, user)
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	err := json.Unmarshal(rec.Body.Bytes(), &resp)
	if err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return rec.Code, resp
}

func expect(t *testing.T, server http.Handler, user, method, path, body, code string) response {
	t.Helper()
	status, resp := call(t, server, user, method, path, body)
	if status != http.StatusOK || resp.Code != code {
		t.Fatalf("%s %s: status = %d, response = %+v; want 200 %s", method, path, status, resp, code)
	}
	return resp
}

func TestDraftEndpoints(t *testing.T) {
	server := allowed()
	created := expect(t, server, maker, "POST", "", partial, "00")
	id, _ := created.Data["draft_id"].(string)
	if id == "" || created.Data["revision"] != "1" || created.Data["updated_at"] == "" || created.Detail != "POST "+draftsPath {
		t.Errorf("created = %+v", created)
	}

	got := expect(t, server, maker, "GET", "/"+id, "", "00")
	payload, _ := json.Marshal(got.Data["payload"])
	if string(payload) != `{"corporate":{"company_code":"ACME01"}}` || got.Data["request_type"] != "REGISTER_CORPORATE" ||
		got.Data["corporate_id"] != "" || got.Data["reason"] != "" || got.Detail != "GET "+draftsPath+"/{draft_id}" {
		t.Errorf("draft = %+v", got)
	}

	saved := expect(t, server, maker, "PUT", "/"+id, `{"revision":"1","request_type":"REGISTER_CORPORATE","reason":"Nasabah baru"}`, "00")
	if saved.Data["revision"] != "2" {
		t.Errorf("saved = %+v", saved)
	}
	expect(t, server, maker, "PUT", "/"+id, `{"revision":"1","request_type":"REGISTER_CORPORATE"}`, "ERR-CCR-013")
	got = expect(t, server, maker, "GET", "/"+id, "", "00")
	payload, _ = json.Marshal(got.Data["payload"])
	if got.Data["reason"] != "Nasabah baru" || string(payload) != "{}" {
		t.Errorf("draft after update = %+v", got)
	}

	list := expect(t, server, maker, "GET", "?page=1&page_size=10", "", "00")
	items, _ := list.Data["items"].([]any)
	if len(items) != 1 || list.Data["total"] != "1" || list.Data["page"] != "1" || list.Data["page_size"] != "10" {
		t.Errorf("list = %+v", list)
	}

	for _, request := range [][3]string{
		{"GET", "/" + id, ""}, {"PUT", "/" + id, `{"revision":"2","request_type":"REGISTER_CORPORATE"}`}, {"POST", "/" + id + "/discard", "{}"},
	} {
		expect(t, server, other, request[0], request[1], request[2], "ERR-CCR-012")
	}
	list = expect(t, server, other, "GET", "", "", "00")
	if items, ok := list.Data["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("items = %v, want an empty array", list.Data["items"])
	}

	discarded := expect(t, server, maker, "POST", "/"+id+"/discard", "{}", "00")
	if discarded.Data == nil || len(discarded.Data) != 0 {
		t.Errorf("data = %v, want {}", discarded.Data)
	}
	expect(t, server, maker, "GET", "/"+id, "", "ERR-CCR-012")
}

func TestRejectedRequests(t *testing.T) {
	for name, tt := range map[string]struct{ method, path, body, code, field string }{
		"malformed body":       {"POST", "", `{`, "ERR-REQUEST-001", ""},
		"payload not object":   {"POST", "", `{"request_type":"REGISTER_CORPORATE","payload":[]}`, "ERR-REQUEST-001", ""},
		"no request type":      {"POST", "", `{}`, "ERR-REQUEST-003", "request_type"},
		"unknown request type": {"POST", "", `{"request_type":"OTHER"}`, "ERR-REQUEST-003", "request_type"},
		"corporate not a UUID": {"POST", "", `{"request_type":"UPDATE_PROFILE","corporate_id":"acme"}`, "ERR-REQUEST-003", "corporate_id"},
		"long reason":          {"POST", "", `{"request_type":"UPDATE_PROFILE","reason":"` + strings.Repeat("a", 501) + `"}`, "ERR-REQUEST-003", "reason"},
		"too large":            {"POST", "", `{"request_type":"UPDATE_PROFILE","payload":{"a":"` + strings.Repeat("a", 64<<10) + `"}}`, "ERR-REQUEST-003", "payload"},
		"no revision":          {"PUT", "/" + unknownID, partial, "ERR-REQUEST-003", "revision"},
		"negative revision":    {"PUT", "/" + unknownID, `{"revision":"-1","request_type":"UPDATE_PROFILE"}`, "ERR-REQUEST-003", "revision"},
		"id not a UUID":        {"GET", "/42", "", "ERR-REQUEST-003", "draft_id"},
		"page not a number":    {"GET", "?page=a", "", "ERR-REQUEST-003", "page"},
		"unknown draft":        {"GET", "/" + unknownID, "", "ERR-CCR-012", ""},
	} {
		t.Run(name, func(t *testing.T) {
			resp := expect(t, allowed(), maker, tt.method, tt.path, tt.body, tt.code)
			if _, ok := resp.Data[tt.field]; tt.field != "" && !ok {
				t.Errorf("data = %v, want field %s", resp.Data, tt.field)
			}
		})
	}
}

func TestAccess(t *testing.T) {
	status, _ := call(t, allowed(), "", "GET", "", "")
	if status != http.StatusUnauthorized {
		t.Errorf("no user context: status = %d, want 401", status)
	}
	expect(t, allowed(), corporate, "GET", "", "", "ERR-CCR-007")
	expect(t, newServer(fakeAuthority{}), maker, "GET", "", "", "ERR-CCR-007")
	expect(t, newServer(fakeAuthority{err: domain.ErrPermissionUnavailable}), maker, "GET", "", "", "ERR-CCR-008")
}
