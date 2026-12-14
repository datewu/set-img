package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/datewu/gtea"
	"github.com/datewu/set-img/internal/k8s"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestScaleResourceRejectsInvalidInput(t *testing.T) {
	m := &myHandler{user: "datewu"}
	cases := []url.Values{
		{"ns": {"wu"}, "kind": {"deploy"}, "name": {"web"}, "replicas": {"-1"}},
		{"ns": {"wu"}, "kind": {"deploy"}, "name": {"web"}, "replicas": {"abc"}},
		{"ns": {"wu"}, "kind": {"pod"}, "name": {"web"}, "replicas": {"1"}},
		{"ns": {""}, "kind": {"deploy"}, "name": {"web"}, "replicas": {"1"}},
	}
	for _, form := range cases {
		req := httptest.NewRequest(http.MethodPut, "/my/scale", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		m.scaleResource(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("form %v: got status %d, want %d", form, w.Code, http.StatusBadRequest)
		}
	}
}

func TestCreateFormRender(t *testing.T) {
	app := gtea.NewApp(context.Background(), gtea.DefaultConfig())
	m := &myHandler{app: app, user: "datewu"}

	req := httptest.NewRequest(http.MethodGet, "/my/create?kind=sts&ns=all", nil)
	req.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	m.createForm(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `name="kind" value="sts" checked`) {
		t.Errorf("expected sts radio checked in body")
	}
	if !strings.Contains(body, `name="ns" value="wu"`) {
		t.Errorf("expected ns=all to normalize to wu")
	}

	reqFull := httptest.NewRequest(http.MethodGet, "/my/create", nil)
	wFull := httptest.NewRecorder()
	m.createForm(wFull, reqFull)
	if wFull.Code != http.StatusOK {
		t.Fatalf("full page status = %d, want 200", wFull.Code)
	}
	if !strings.Contains(wFull.Body.String(), "<!doctype html>") {
		t.Errorf("expected full html layout when HX-Request is absent")
	}

	reqHistory := httptest.NewRequest(http.MethodGet, "/my/create", nil)
	reqHistory.Header.Set("HX-Request", "true")
	reqHistory.Header.Set("HX-History-Restore-Request", "true")
	wHistory := httptest.NewRecorder()
	m.createForm(wHistory, reqHistory)
	if !strings.Contains(wHistory.Body.String(), "<!doctype html>") {
		t.Errorf("expected full html layout when htmx restores history")
	}
}

func TestParseCreateWorkloadForm(t *testing.T) {
	form := url.Values{
		"ns":                  {"wu"},
		"kind":                {"deploy"},
		"name":                {"zhongzi"},
		"image":               {"ghcr.io/datewu/zhongzi:v0.8.0"},
		"replicas":            {"2"},
		"env_key":             {"DATABASE_URL", ""},
		"env_val":             {"postgres://db/app", "ignored"},
		"enable_service":      {"true"},
		"svc_name":            {"torrent-dl"},
		"svc_container_port":  {"8080"},
		"svc_port":            {"80"},
		"svc_port_name":       {"api"},
		"svc_protocol":        {"TCP"},
		"enable_ingress":      {"true"},
		"ingress_domain":      {"dl.deoops.com"},
		"ingress_managed_cdn": {"true"},
		"vol_claim":           {"downloads", "shared"},
		"vol_mount_path":      {"/data", "/cache"},
		"vol_mode":            {"new", "existing"},
		"vol_size":            {"50Gi", "10Gi"},
		"cname":               {"torrent"},
		"pull_policy":         {"Always"},
		"cpu_limit":           {"800m"},
		"mem_limit":           {"1Gi"},
	}
	req := httptest.NewRequest(http.MethodPost, "/my/create", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	spec, err := parseCreateWorkloadForm(req, "datewu")
	if err != nil {
		t.Fatalf("parseCreateWorkloadForm error: %v", err)
	}
	if spec.Owner != "datewu" || spec.Replicas != 2 || spec.ContainerName != "torrent" {
		t.Errorf("unexpected spec fields: %+v", spec)
	}
	if len(spec.Env) != 1 || spec.Env[0].Name != "DATABASE_URL" {
		t.Errorf("unexpected env: %+v", spec.Env)
	}
	if !spec.Service.Enabled || spec.Service.ContainerPort != 8080 || spec.Service.Name != "torrent-dl" {
		t.Errorf("unexpected service spec: %+v", spec.Service)
	}
	if !spec.Ingress.Enabled || spec.Ingress.Domain != "dl.deoops.com" || !spec.Ingress.ManagedCDN {
		t.Errorf("unexpected ingress spec: %+v", spec.Ingress)
	}
	if len(spec.Volumes) != 2 || spec.Volumes[0].Existing || !spec.Volumes[1].Existing {
		t.Errorf("unexpected volumes: %+v", spec.Volumes)
	}
}

func TestCreateWorkloadHandler(t *testing.T) {
	fc := fake.NewClientset()
	k8s.SetClient(fc)
	t.Cleanup(func() { k8s.SetClient(nil) })

	app := gtea.NewApp(context.Background(), gtea.DefaultConfig())
	m := &myHandler{app: app, user: "datewu"}

	t.Run("rejects invalid inputs with 400", func(t *testing.T) {
		badCases := []url.Values{
			{"kind": {"deploy"}, "name": {"web"}, "image": {"nginx:latest"}, "replicas": {"-1"}},
			{"kind": {"deploy"}, "name": {"web"}, "image": {"nginx:latest"}, "enable_service": {"true"}, "svc_container_port": {"99999"}},
			{"kind": {"deploy"}, "name": {""}, "image": {"nginx:latest"}},
			{"kind": {"deploy"}, "name": {"web"}, "image": {"nginx:latest"}, "enable_ingress": {"true"}, "ingress_domain": {"web.deoops.com"}},
		}
		for _, form := range badCases {
			req := httptest.NewRequest(http.MethodPost, "/my/create", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			m.createWorkload(w, req)
			if w.Code != http.StatusBadRequest {
				t.Errorf("form %v: status = %d, want 400 (body=%s)", form, w.Code, w.Body.String())
			}
		}
	})

	t.Run("htmx create deployment succeeds and renders updated table", func(t *testing.T) {
		form := url.Values{
			"ns":                 {"wu"},
			"kind":               {"deploy"},
			"name":               {"demo-web"},
			"image":              {"ghcr.io/datewu/demo:v0.1.0"},
			"replicas":           {"1"},
			"enable_service":     {"true"},
			"svc_container_port": {"8080"},
		}
		req := httptest.NewRequest(http.MethodPost, "/my/create", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		m.createWorkload(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
		}
		if got := w.Header().Get("HX-Push-Url"); got != "/my/deploys?ns=wu" {
			t.Errorf("HX-Push-Url = %q, want /my/deploys?ns=wu", got)
		}
		if !strings.Contains(w.Body.String(), "demo-web") {
			t.Errorf("expected rendered table to include newly created demo-web")
		}
	})

	t.Run("duplicate workload returns 409 conflict", func(t *testing.T) {
		form := url.Values{
			"ns":       {"wu"},
			"kind":     {"deploy"},
			"name":     {"demo-web"},
			"image":    {"ghcr.io/datewu/demo:v0.1.0"},
			"replicas": {"1"},
		}
		req := httptest.NewRequest(http.MethodPost, "/my/create", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		m.createWorkload(w, req)

		if w.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body=%s)", w.Code, w.Body.String())
		}
	})

	t.Run("non-htmx create statefulset redirects with 303", func(t *testing.T) {
		form := url.Values{
			"ns":       {"wu"},
			"kind":     {"sts"},
			"name":     {"demo-db"},
			"image":    {"postgres:16"},
			"replicas": {"1"},
		}
		req := httptest.NewRequest(http.MethodPost, "/my/create", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		m.createWorkload(w, req)

		if w.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", w.Code)
		}
		if loc := w.Header().Get("Location"); loc != "/my/sts?ns=wu" {
			t.Errorf("Location = %q, want /my/sts?ns=wu", loc)
		}
	})
}

func TestDeploysAndStsByNamespaces(t *testing.T) {
	replicas := int32(1)
	fc := fake.NewClientset(
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "redis-cache",
				Namespace: "db",
				Labels:    map[string]string{"image-user": "datewu"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "redis", Image: "redis:7-alpine"}},
					},
				},
			},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "web-api",
				Namespace: "wu",
				Labels:    map[string]string{"image-user": "datewu"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "web", Image: "ghcr.io/datewu/web:v1.0.0"}},
					},
				},
			},
		},
		&appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pg-primary",
				Namespace: "db",
				Labels:    map[string]string{"image-user": "datewu"},
			},
			Spec: appsv1.StatefulSetSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "postgres", Image: "postgres:16"}},
					},
				},
			},
		},
		&appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "wu-store",
				Namespace: "wu",
				Labels:    map[string]string{"image-user": "datewu"},
			},
			Spec: appsv1.StatefulSetSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "store", Image: "busybox:latest"}},
					},
				},
			},
		},
	)
	k8s.SetClient(fc)
	t.Cleanup(func() { k8s.SetClient(nil) })

	cfg := gtea.DefaultConfig()
	app := gtea.NewApp(context.Background(), cfg)
	routerHandler := New(app)

	t.Run("query deploys under db namespace returns redis-cache", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/my/deploys?ns=db", nil)
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		routerHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "redis-cache") {
			t.Errorf("expected redis-cache in db namespace response")
		}
		if strings.Contains(body, "web-api") {
			t.Errorf("did not expect wu deployment web-api when querying db namespace")
		}
		if !strings.Contains(body, `hx-get="/my/deploys?ns=all"`) {
			t.Errorf("expected deploys table to link to /my/deploys?ns=all")
		}
	})

	t.Run("query deploys with ns=all groups deployments across namespaces", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/my/deploys?ns=all", nil)
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		routerHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		body := w.Body.String()
		for _, want := range []string{
			`data-ns="db"`,
			`data-ns="wu"`,
			"redis-cache",
			"web-api",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("expected ns=all deploys response to contain %q", want)
			}
		}
	})

	t.Run("history restore returns the full page", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/my/deploys?ns=all", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-History-Restore-Request", "true")
		w := httptest.NewRecorder()
		routerHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		for _, want := range []string{"<!doctype html>", `id="content"`, `class="dashboard-table"`} {
			if !strings.Contains(body, want) {
				t.Errorf("expected history-restore response to contain %q", want)
			}
		}
	})

	t.Run("query deploys with whitespace comma list normalizes namespaces", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/my/deploys?ns="+url.QueryEscape(" db , wu , db "), nil)
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		routerHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		body := w.Body.String()
		if strings.Count(body, `id="row-redis-cache-db"`) != 1 {
			t.Errorf("expected deduplicated redis-cache row, got count=%d", strings.Count(body, `id="row-redis-cache-db"`))
		}
		if !strings.Contains(body, "web-api") {
			t.Errorf("expected web-api in multi-namespace response")
		}
	})

	t.Run("query sts with ns=all groups statefulsets across namespaces", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/my/sts?ns=all", nil)
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()
		routerHandler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		body := w.Body.String()
		for _, want := range []string{
			`hx-get="/my/sts?ns=all"`,
			`data-ns="db"`,
			`data-ns="wu"`,
			"pg-primary",
			"wu-store",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("expected ns=all sts response to contain %q", want)
			}
		}
	})
}
