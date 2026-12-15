package front

import (
	"bytes"
	"strings"
	"testing"

	apps "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

func TestTableResourcesUseReadyReplicas(t *testing.T) {
	desired := int32(3)
	deploy := &apps.Deployment{
		Spec: apps.DeploymentSpec{
			Replicas: &desired,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: "nginx:1.25"}}},
			},
		},
	}
	deploy.Name = "web"
	deploy.Namespace = "wu"
	deploy.Status.ReadyReplicas = 1

	sts := &apps.StatefulSet{
		Spec: apps.StatefulSetSpec{
			Replicas: &desired,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "db", Image: "redis:7"}}},
			},
		},
	}
	sts.Name = "db"
	sts.Namespace = "db"
	sts.Status.ReadyReplicas = 0

	view := TableView{Namespace: "all", Kind: "deploy"}
	view.AddDeploys([]apps.Deployment{*deploy})

	if len(view.Data) != 1 {
		t.Fatalf("len(view.Data) = %d, want 1", len(view.Data))
	}
	if view.Data[0].Replicas != 3 || view.Data[0].ReadyReplicas != 1 {
		t.Errorf("deploy replicas = %d/%d, want ready 1 / desired 3", view.Data[0].ReadyReplicas, view.Data[0].Replicas)
	}

	var buf bytes.Buffer
	if err := view.Render(&buf); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	rendered := buf.String()
	for _, want := range []string{
		`class="replicas-ready" title="Ready replicas">1</span>`,
		`name="replicas" value="3"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered table missing %q", want)
		}
	}

	view.AddSts([]apps.StatefulSet{*sts})
	if len(view.Data) != 1 || view.Data[0].Replicas != 3 || view.Data[0].ReadyReplicas != 0 {
		t.Fatalf("sts data = %+v, want one with ready 0 / desired 3", view.Data)
	}
	renderedSts := &bytes.Buffer{}
	if err := view.Render(renderedSts); err != nil {
		t.Fatalf("Render sts failed: %v", err)
	}
	if !strings.Contains(renderedSts.String(), `class="replicas-ready" title="Ready replicas">0</span>`) {
		t.Errorf("rendered sts table missing ready 0")
	}
}

func TestTableViewRender(t *testing.T) {
	view := TableView{
		Description: "test description",
		Namespace:   "test-ns",
		Kind:        "deploy",
		Data: []Resource{
			{
				Name:          "test-deploy",
				Namespace:     "test-ns",
				Replicas:      3,
				ReadyReplicas: 2,
				Age:           "10d",
				Containers: []Container{
					{
						Name:  "web",
						Image: "nginx:latest",
						Env: []EnvKeyVal{
							{Key: "ENV_VAR", Value: "val"},
						},
					},
					{
						Name:  "sidecar",
						Image: "busybox:latest",
						Env:   []EnvKeyVal{},
					},
				},
			},
		},
	}

	var buf bytes.Buffer
	err := view.Render(&buf)
	if err != nil {
		t.Fatalf("Failed to render table content: %v", err)
	}

	rendered := buf.String()
	for _, want := range []string{
		`<th>Ready</th>`,
		`hx-put="/my/scale"`,
		`class="replicas-group"`,
		`class="replicas-ready" title="Ready replicas">2</span>`,
		`class="replicas-sep" aria-hidden="true">/</span>`,
		`name="replicas" value="3"`,
		`class="form-input replicas-input"`,
		`data-current="3"`,
		`href="/my/create?kind=deploy&ns=test-ns"`,
		`hx-get="/my/deploys?ns=all"`,
		`<form hx-get="/my/deploys"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered table is missing %q", want)
		}
	}
	if strings.Contains(rendered, `/my/deploy?`) || strings.Contains(rendered, `hx-get="/my/deploy"`) {
		t.Errorf("rendered deploy table must route to /my/deploys, not /my/deploy")
	}

	layout := NewLayout("test-user", "development")
	var bufFull bytes.Buffer
	err = view.FullPageRender(&bufFull, layout)
	if err != nil {
		t.Fatalf("Failed to render full page: %v", err)
	}

	t.Logf("Rendered full page length: %d", bufFull.Len())
}

func TestTableViewNamespaceGrouping(t *testing.T) {
	view := TableView{
		Description: "deployments by datewu",
		Namespace:   "all",
		Kind:        "deploy",
		User:        "datewu",
		Data: []Resource{
			{
				Name:       "web",
				Namespace:  "wu",
				Replicas:   1,
				Age:        "2d",
				Containers: []Container{{Name: "web", Image: "nginx:1.25"}},
			},
			{
				Name:       "redis-cache",
				Namespace:  "db",
				Replicas:   1,
				Age:        "5d",
				Containers: []Container{{Name: "redis", Image: "redis:7"}},
			},
		},
	}

	groups := view.NamespaceGroups()
	if len(groups) != 2 {
		t.Fatalf("len(groups) = %d, want 2", len(groups))
	}
	if groups[0].Namespace != "db" || groups[1].Namespace != "wu" {
		t.Fatalf("unexpected group order: %+v", groups)
	}

	var buf bytes.Buffer
	if err := view.Render(&buf); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	rendered := buf.String()
	for _, want := range []string{
		`All Namespaces`,
		`class="ns-group-row" data-ns="db"`,
		`class="ns-group-row" data-ns="wu"`,
		`hx-get="/my/deploys?ns=db"`,
		`redis-cache`,
		`name="ns" value="db"`,
		`name="ns" value="wu"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered grouped table missing %q", want)
		}
	}
	dbPos := strings.Index(rendered, `data-ns="db"`)
	wuPos := strings.Index(rendered, `data-ns="wu"`)
	if dbPos == -1 || wuPos == -1 || dbPos >= wuPos {
		t.Errorf("expected db group before wu group in rendered HTML")
	}
}
