package front

import (
	"fmt"
	"html/template"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	apps "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

var tableTpl *template.Template

var tableTplWithLayout *template.Template

func initTable() error {
	tableTpl = template.Must(template.New("table").ParseFiles(filepath.Join(rootDir, "table.html")))
	t, err := tableTpl.Clone()
	if err != nil {
		return err
	}
	tableTplWithLayout, err = t.AddParseTree("full table with layout", layoutTpl.Tree.Copy())
	if err != nil {
		return err
	}
	return nil
}

// TableView ...
type TableView struct {
	Description string
	Namespace   string
	Kind        string
	User        string
	Data        []Resource
}

// NamespaceGroup groups resources belonging to the same Kubernetes namespace.
type NamespaceGroup struct {
	Namespace string
	Items     []Resource
}

// AddDeploys ...
func (t *TableView) AddDeploys(ds []apps.Deployment) {
	var res []Resource
	for _, d := range ds {
		res = append(res, *newDeployResource(&d))
	}
	t.Data = res
}

// AddSts ...
func (t *TableView) AddSts(ss []apps.StatefulSet) {
	var res []Resource
	for _, s := range ss {
		res = append(res, *newStsResource(&s))
	}
	t.Data = res
}

type Resource struct {
	Containers    []Container
	Name          string
	Namespace     string
	Replicas      int
	ReadyReplicas int
	Age           string
}

type EnvKeyVal struct {
	Key   string
	Value string
}

type Container struct {
	Name, Image string
	Env         []EnvKeyVal
}

func mapEnv(env []corev1.EnvVar) []EnvKeyVal {
	res := make([]EnvKeyVal, len(env))
	for i, ev := range env {
		if ev.ValueFrom == nil {
			res[i] = EnvKeyVal{Key: ev.Name, Value: ev.Value}
		} else {
			vf := ev.ValueFrom
			var val string
			if vf.ConfigMapKeyRef != nil {
				val = fmt.Sprintf("valueFrom(configMapKeyRef:%s:%s)", vf.ConfigMapKeyRef.Name, vf.ConfigMapKeyRef.Key)
			} else if vf.SecretKeyRef != nil {
				val = fmt.Sprintf("valueFrom(secretKeyRef:%s:%s)", vf.SecretKeyRef.Name, vf.SecretKeyRef.Key)
			} else if vf.FieldRef != nil {
				val = fmt.Sprintf("valueFrom(fieldRef:%s)", vf.FieldRef.FieldPath)
			} else if vf.ResourceFieldRef != nil {
				val = fmt.Sprintf("valueFrom(resourceFieldRef:%s:%s)", vf.ResourceFieldRef.ContainerName, vf.ResourceFieldRef.Resource)
			} else {
				val = "valueFrom(unknown)"
			}
			res[i] = EnvKeyVal{Key: ev.Name, Value: val}
		}
	}
	return res
}

func (r *Resource) formatAge(t time.Time) {
	d := time.Now().Round(time.Hour).Sub(t.Round(time.Hour))
	age := ""
	if d.Hours() > 24 {
		days := d.Hours() / 24
		if days > 365 {
			years := days / 365
			y := int(years)
			age = fmt.Sprintf("%dy", y)
			d -= time.Duration(y*365*24) * time.Hour
			days = d.Hours() / 24
		}
		if days > 1 {
			i := int(days)
			age = fmt.Sprintf("%dd", i)
			d -= time.Duration(i*24) * time.Hour
		}
	}
	age += d.String()
	r.Age = strings.ReplaceAll(age, "0m0s", "")
}

func newDeployResource(d *apps.Deployment) *Resource {
	replicas := 0
	if d.Spec.Replicas != nil {
		replicas = int(*d.Spec.Replicas)
	}
	res := &Resource{
		Name:          d.Name,
		Namespace:     d.Namespace,
		Replicas:      replicas,
		ReadyReplicas: int(d.Status.ReadyReplicas),
	}
	res.formatAge(d.ObjectMeta.GetCreationTimestamp().Time)
	containes := d.Spec.Template.Spec.Containers
	cs := make([]Container, len(containes))
	for i, c := range containes {
		cs[i] = Container{
			Name:  c.Name,
			Image: c.Image,
			Env:   mapEnv(c.Env),
		}
	}
	res.Containers = cs
	return res
}

func newStsResource(s *apps.StatefulSet) *Resource {
	replicas := 0
	if s.Spec.Replicas != nil {
		replicas = int(*s.Spec.Replicas)
	}
	res := &Resource{
		Name:          s.Name,
		Namespace:     s.Namespace,
		Replicas:      replicas,
		ReadyReplicas: int(s.Status.ReadyReplicas),
	}
	res.formatAge(s.ObjectMeta.GetCreationTimestamp().Time)
	containes := s.Spec.Template.Spec.Containers
	cs := make([]Container, len(containes))
	for i, c := range containes {
		cs[i] = Container{
			Name:  c.Name,
			Image: c.Image,
			Env:   mapEnv(c.Env),
		}
	}
	res.Containers = cs
	return res
}

func (t TableView) Render(w io.Writer) error {
	return tableTpl.ExecuteTemplate(w, "content", t)
}

// FullPageRender ...
func (t TableView) FullPageRender(w io.Writer, l LayoutView) error {
	l.Content = t
	return l.render(w, tableTplWithLayout)
}

// RouteKind returns the URL path segment for this workload kind ("deploys" or "sts").
func (t TableView) RouteKind() string {
	if t.Kind == "sts" {
		return "sts"
	}
	return "deploys"
}

// TotalCount returns the total number of workloads across all groups.
func (t TableView) TotalCount() int {
	return len(t.Data)
}

// IsMultiNamespace reports whether the current view spans "all" or multiple namespaces.
func (t TableView) IsMultiNamespace() bool {
	ns := strings.TrimSpace(t.Namespace)
	if ns == "" || strings.EqualFold(ns, "all") || strings.Contains(ns, ",") {
		return true
	}
	return len(t.NamespaceGroups()) > 1
}

// NamespaceGroups groups resources by Kubernetes namespace in deterministic order.
func (t TableView) NamespaceGroups() []NamespaceGroup {
	if len(t.Data) == 0 {
		return nil
	}
	byNs := make(map[string][]Resource)
	for _, item := range t.Data {
		ns := item.Namespace
		if ns == "" {
			ns = "default"
		}
		byNs[ns] = append(byNs[ns], item)
	}
	for ns, items := range byNs {
		sort.Slice(items, func(i, j int) bool {
			return items[i].Name < items[j].Name
		})
		byNs[ns] = items
	}

	var orderedNs []string
	added := make(map[string]struct{})
	rawNs := strings.TrimSpace(t.Namespace)
	if strings.Contains(rawNs, ",") && !strings.EqualFold(rawNs, "all") {
		for _, p := range strings.Split(rawNs, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, ok := byNs[p]; !ok {
				continue
			}
			if _, ok := added[p]; ok {
				continue
			}
			added[p] = struct{}{}
			orderedNs = append(orderedNs, p)
		}
	}

	var remaining []string
	for ns := range byNs {
		if _, ok := added[ns]; !ok {
			remaining = append(remaining, ns)
		}
	}
	sort.Strings(remaining)
	orderedNs = append(orderedNs, remaining...)

	groups := make([]NamespaceGroup, 0, len(orderedNs))
	for _, ns := range orderedNs {
		groups = append(groups, NamespaceGroup{
			Namespace: ns,
			Items:     byNs[ns],
		})
	}
	return groups
}

// ActiveNamespaces parses comma-separated namespaces for rendering tags
func (t TableView) ActiveNamespaces() []string {
	ns := strings.TrimSpace(t.Namespace)
	if strings.EqualFold(ns, "all") || ns == "" {
		return []string{"all"}
	}
	var res []string
	seen := make(map[string]struct{})
	parts := strings.Split(ns, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.EqualFold(p, "all") {
			return []string{"all"}
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		res = append(res, p)
	}
	if len(res) == 0 {
		return []string{"all"}
	}
	return res
}

// CreateNamespace returns a concrete namespace suitable for pre-filling the create form.
func (t TableView) CreateNamespace() string {
	ns := strings.TrimSpace(t.Namespace)
	if ns == "" || strings.EqualFold(ns, "all") {
		return "wu"
	}
	if strings.Contains(ns, ",") {
		for _, p := range strings.Split(ns, ",") {
			p = strings.TrimSpace(p)
			if p != "" && !strings.EqualFold(p, "all") {
				return p
			}
		}
		return "wu"
	}
	return ns
}
