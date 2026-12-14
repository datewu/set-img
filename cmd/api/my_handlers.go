package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/datewu/gtea"
	"github.com/datewu/gtea/handler"
	"github.com/datewu/set-img/front"
	"github.com/datewu/set-img/internal/auth/github"
	"github.com/datewu/set-img/internal/k8s"
	apps_v1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func serverVersion(a *gtea.App) func(w http.ResponseWriter, r *http.Request) {
	version := a.GetMetaData("version")
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "application/json" || r.Header.Get("HX-Request") == "" {
			handler.Version(version)
			return
		}
		htmx := fmt.Sprintf(`<span>%s</span>`, version)
		handler.OKText(w, htmx)
	}
}

type ghLoginHandler struct {
	app *gtea.App
}

func (ghLoginHandler) init(w http.ResponseWriter, r *http.Request) {
	htmx := fmt.Sprintf(`<a hx-boost="false" href="%s/login/oauth/authorize?client_id=%s">Login</a>`,
		github.URL, os.Getenv("GITHUB-APP-CID"))
	handler.OKText(w, htmx)
}

func (g ghLoginHandler) callback(w http.ResponseWriter, r *http.Request) {
	code := handler.ReadQuery(r, "code", "")
	if code == "" {
		handler.BadRequestErr(w, fmt.Errorf("code is empty"))
		return
	}
	token, err := github.GetToken(os.Getenv("GITHUB-APP-CID"),
		os.Getenv("GITHUB-APP-SECRET"), code)
	if err != nil {
		// handler.BadRequestErr(w, err)
		handler.ServerErr(w, err)
		return
	}
	handler.SetSimpleCookie(w, r, github.CookieName, token.AccessToken)
	http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
}

type myHandler struct {
	app   *gtea.App
	user  string
	token string
}

// isFullPageRequest reports whether the response must include the full layout.
// htmx 4 restores browser history by re-fetching the URL (it no longer keeps an
// HTML snapshot in localStorage) and flags that fetch with
// HX-History-Restore-Request, so those responses need the whole page.
func isFullPageRequest(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "" ||
		r.Header.Get("HX-History-Restore-Request") == "true"
}

func (m *myHandler) profile(w http.ResponseWriter, r *http.Request) {
	view := front.ProfileView{User: m.user}
	if isFullPageRequest(r) {
		layout := front.NewLayout(m.user, m.app.Env())
		if err := view.FullPageRender(w, layout); err != nil {
			handler.ServerErr(w, err)
		}
		return
	}
	if err := view.Render(w); err != nil {
		handler.ServerErr(w, err)
	}
}

func (m *myHandler) logout(w http.ResponseWriter, r *http.Request) {
	handler.ClearSimpleCookie(w, github.CookieName)
	// http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
	w.Header().Add("HX-Redirect", "/")
	handler.OKText(w, "logout")
}

func (m *myHandler) deploys(w http.ResponseWriter, r *http.Request) {
	ns := normalizeNamespaceQuery(handler.ReadQuery(r, "ns", k8s.DefaultNamespace))
	view, err := m.buildWorkloadTable("deploy", ns)
	if err != nil {
		handler.ServerErr(w, err)
		return
	}
	m.renderTableView(w, r, view)
}

func (m *myHandler) sts(w http.ResponseWriter, r *http.Request) {
	ns := normalizeNamespaceQuery(handler.ReadQuery(r, "ns", k8s.DefaultNamespace))
	view, err := m.buildWorkloadTable("sts", ns)
	if err != nil {
		handler.ServerErr(w, err)
		return
	}
	m.renderTableView(w, r, view)
}

func (m *myHandler) buildWorkloadTable(kind, ns string) (*front.TableView, error) {
	ns = normalizeNamespaceQuery(ns)
	label := fmt.Sprintf("image-user=%s", m.user)
	view := &front.TableView{
		Namespace: ns,
		Kind:      kind,
		User:      m.user,
	}
	switch kind {
	case "deploy":
		view.Description = "deployments by " + m.user
		ds, err := listForNamespaces(ns, func(n string) ([]apps_v1.Deployment, error) {
			return k8s.ListDeployWithLabels(n, label)
		})
		if err != nil {
			return nil, err
		}
		view.AddDeploys(ds)
	case "sts":
		view.Description = "statefulsets by " + m.user
		ss, err := listForNamespaces(ns, func(n string) ([]apps_v1.StatefulSet, error) {
			return k8s.ListStsWithLabels(n, label)
		})
		if err != nil {
			return nil, err
		}
		view.AddSts(ss)
	default:
		return nil, fmt.Errorf("unsupported workload kind: %s", kind)
	}
	return view, nil
}

func normalizeNamespaceQuery(ns string) string {
	ns = strings.TrimSpace(ns)
	if ns == "" {
		return k8s.DefaultNamespace
	}
	if strings.EqualFold(ns, "all") {
		return "all"
	}
	if !strings.Contains(ns, ",") {
		return ns
	}
	seen := make(map[string]struct{})
	var parts []string
	for _, p := range strings.Split(ns, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.EqualFold(p, "all") {
			return "all"
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return k8s.DefaultNamespace
	}
	return strings.Join(parts, ",")
}

func listForNamespaces[T any](ns string, fetch func(string) ([]T, error)) ([]T, error) {
	ns = normalizeNamespaceQuery(ns)
	if ns == "all" || ns == "" {
		return fetch("")
	}
	if !strings.Contains(ns, ",") {
		return fetch(ns)
	}
	var out []T
	for _, n := range strings.Split(ns, ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		items, err := fetch(n)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

func (m *myHandler) renderTableView(w http.ResponseWriter, r *http.Request, view *front.TableView) {
	if isFullPageRequest(r) {
		layout := front.NewLayout(m.user, m.app.Env())
		if err := view.FullPageRender(w, layout); err != nil {
			handler.ServerErr(w, err)
		}
		return
	}
	if err := view.Render(w); err != nil {
		handler.ServerErr(w, err)
	}
}

func (m *myHandler) createForm(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(handler.ReadQuery(r, "kind", "deploy"))
	if kind != "sts" {
		kind = "deploy"
	}
	ns := strings.TrimSpace(handler.ReadQuery(r, "ns", k8s.DefaultNamespace))
	if ns == "" || ns == "all" || strings.Contains(ns, ",") {
		ns = k8s.DefaultNamespace
	}
	view := front.CreateView{
		User:      m.user,
		Kind:      kind,
		Namespace: ns,
	}
	if isFullPageRequest(r) {
		layout := front.NewLayout(m.user, m.app.Env())
		if err := view.FullPageRender(w, layout); err != nil {
			handler.ServerErr(w, err)
		}
		return
	}
	if err := view.Render(w); err != nil {
		handler.ServerErr(w, err)
	}
}

func (m *myHandler) createWorkload(w http.ResponseWriter, r *http.Request) {
	spec, err := parseCreateWorkloadForm(r, m.user)
	if err != nil {
		handler.BadRequestMsg(w, err.Error())
		return
	}
	if err := spec.Create(r.Context()); err != nil {
		if errors.Is(err, k8s.ErrValidation) {
			handler.BadRequestMsg(w, err.Error())
			return
		}
		if apierrors.IsAlreadyExists(err) {
			handler.WriteJSON(w, http.StatusConflict, handler.Envelope{"error": err.Error()}, nil)
			return
		}
		handler.ServerErr(w, err)
		return
	}

	routeKind := "deploys"
	if spec.Kind == "sts" {
		routeKind = "sts"
	}
	targetURL := fmt.Sprintf("/my/%s?ns=%s", routeKind, url.QueryEscape(spec.Ns))
	if r.Header.Get("HX-Request") != "" {
		view, err := m.buildWorkloadTable(spec.Kind, spec.Ns)
		if err != nil {
			w.Header().Set("HX-Redirect", targetURL)
			handler.OKText(w, "ok")
			return
		}
		w.Header().Set("HX-Push-Url", targetURL)
		m.renderTableView(w, r, view)
		return
	}
	http.Redirect(w, r, targetURL, http.StatusSeeOther)
}

func parseCreateWorkloadForm(r *http.Request, owner string) (*k8s.CreateWorkloadSpec, error) {
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	replicas := int64(1)
	if raw := strings.TrimSpace(r.FormValue("replicas")); raw != "" {
		val, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || val < 0 {
			return nil, errors.New("replicas must be a non-negative integer")
		}
		replicas = val
	}

	spec := &k8s.CreateWorkloadSpec{
		Ns:              strings.TrimSpace(r.FormValue("ns")),
		Kind:            strings.TrimSpace(r.FormValue("kind")),
		Name:            strings.TrimSpace(r.FormValue("name")),
		ContainerName:   strings.TrimSpace(r.FormValue("cname")),
		Image:           strings.TrimSpace(r.FormValue("image")),
		ImagePullPolicy: strings.TrimSpace(r.FormValue("pull_policy")),
		Replicas:        int32(replicas),
		Env:             parseEnvForm(r.Form),
		CPULimit:        strings.TrimSpace(r.FormValue("cpu_limit")),
		MemoryLimit:     strings.TrimSpace(r.FormValue("mem_limit")),
		Owner:           owner,
	}

	if isFormChecked(r.FormValue("enable_service")) {
		cPort, err := parsePortField(r.FormValue("svc_container_port"), 0)
		if err != nil || cPort == 0 {
			return nil, errors.New("container port must be between 1 and 65535")
		}
		sPort, err := parsePortField(r.FormValue("svc_port"), k8s.DefaultServicePort)
		if err != nil {
			return nil, errors.New("service port must be between 1 and 65535")
		}
		spec.Service = k8s.ServiceSpec{
			Enabled:       true,
			Name:          strings.TrimSpace(r.FormValue("svc_name")),
			ContainerPort: cPort,
			ServicePort:   sPort,
			PortName:      strings.TrimSpace(r.FormValue("svc_port_name")),
			Protocol:      strings.TrimSpace(r.FormValue("svc_protocol")),
		}
	}

	if isFormChecked(r.FormValue("enable_ingress")) {
		spec.Ingress = k8s.IngressSpec{
			Enabled:    true,
			Domain:     strings.TrimSpace(r.FormValue("ingress_domain")),
			ManagedCDN: isFormChecked(r.FormValue("ingress_managed_cdn")),
		}
	}

	claims := r.Form["vol_claim"]
	mounts := r.Form["vol_mount_path"]
	modes := r.Form["vol_mode"]
	sizes := r.Form["vol_size"]
	volCount := max(len(claims), len(mounts))
	for i := 0; i < volCount; i++ {
		claim := sliceAt(claims, i)
		mount := sliceAt(mounts, i)
		mode := sliceAt(modes, i)
		size := sliceAt(sizes, i)
		if claim == "" && mount == "" {
			continue
		}
		spec.Volumes = append(spec.Volumes, k8s.VolumeMountSpec{
			ClaimName:   claim,
			MountPath:   mount,
			Existing:    mode == "existing",
			StorageSize: size,
		})
	}

	return spec, nil
}

func isFormChecked(v string) bool {
	v = strings.TrimSpace(v)
	return v == "true" || v == "on" || v == "1"
}

func parsePortField(raw string, defaultPort int32) (int32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultPort, nil
	}
	p, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || p < 1 || p > 65535 {
		return 0, errors.New("invalid port")
	}
	return int32(p), nil
}

func sliceAt(s []string, idx int) string {
	if idx < 0 || idx >= len(s) {
		return ""
	}
	return strings.TrimSpace(s[idx])
}

func parseEnvForm(form url.Values) []k8s.EnvVar {
	keys, ok := form["env_key"]
	if !ok {
		return nil
	}
	vals := form["env_val"]
	envs := make([]k8s.EnvVar, 0, len(keys))
	for i, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		val := ""
		if i < len(vals) {
			val = strings.TrimSpace(vals[i])
		}
		envs = append(envs, k8s.EnvVar{Name: key, Value: val})
	}
	return envs
}

func (m *myHandler) updateCDN(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		handler.BadRequestErr(w, err)
		return
	}
	subdomain := strings.TrimSpace(r.FormValue("subdomain"))
	ns := strings.TrimSpace(r.FormValue("namespace"))
	if subdomain == "" {
		handler.BadRequestMsg(w, "subdomain is required")
		return
	}
	if ns == "" {
		ns = "wu"
	}
	sites, err := k8s.ListIngressSitesByLabel(ns, fmt.Sprintf("ingress-user=%s", m.user))
	if err != nil {
		handler.ServerErr(w, err)
		return
	}
	allowed := false
	for _, s := range sites {
		if s.Subdomain == subdomain {
			allowed = true
			break
		}
	}
	if !allowed {
		handler.BadRequestMsg(w, "you do not have permission to update CDN for this site")
		return
	}
	site := subdomain + ".deoops.com"
	go set_cdn(site)
	handler.OKText(w, fmt.Sprintf("CDN update triggered for %s", site))
}

func (m *myHandler) scaleResource(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		handler.BadRequestErr(w, err)
		return
	}
	replicas, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("replicas")), 10, 32)
	if err != nil || replicas < 0 {
		handler.BadRequestMsg(w, "replicas must be a non-negative integer")
		return
	}
	ns := strings.TrimSpace(r.FormValue("ns"))
	kind := strings.TrimSpace(r.FormValue("kind"))
	name := strings.TrimSpace(r.FormValue("name"))
	if ns == "" || name == "" || (kind != "deploy" && kind != "sts") {
		handler.BadRequestMsg(w, "invalid scale resource")
		return
	}
	s := k8s.ScalePath{
		Ns:       ns,
		Kind:     kind,
		Name:     name,
		Replicas: int32(replicas),
	}
	if err := s.Scale(fmt.Sprintf("image-user=%s", m.user)); err != nil {
		handler.ServerErr(w, err)
		return
	}
	handler.OKText(w, "ok")
}

func (m *myHandler) updateResouce(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		handler.BadRequestErr(w, err)
		return
	}
	c := k8s.ContainerPath{
		Ns:    r.FormValue("ns"),
		Kind:  r.FormValue("kind"),
		Name:  r.FormValue("name"),
		CName: r.FormValue("cname"),
		Img:   r.FormValue("image"),
	}
	if _, ok := r.Form["env_key"]; ok {
		c.UpdateEnv = true
		c.Env = parseEnvForm(r.Form)
	}
	err = c.UpdateResource(fmt.Sprintf("image-user=%s", m.user))
	if err != nil {
		handler.ServerErr(w, err)
		return
	}
	handler.OKText(w, "ok")
}
