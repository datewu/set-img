package front

import (
	"bytes"
	"strings"
	"testing"
)

func TestCreateViewRender(t *testing.T) {
	view := CreateView{
		User:      "datewu",
		Kind:      "deploy",
		Namespace: "wu",
	}

	var buf bytes.Buffer
	if err := view.Render(&buf); err != nil {
		t.Fatalf("Failed to render create fragment: %v", err)
	}
	rendered := buf.String()
	for _, want := range []string{
		`hx-post="/my/create"`,
		`name="ns" value="wu"`,
		`name="replicas" value="1"`,
		`name="image"`,
		`id="toggle-advance-btn"`,
		`name="enable_service"`,
		`name="enable_ingress"`,
		`name="ingress_managed_cdn"`,
		`addVolumeRow()`,
		`oninput="inheritCreateName(this.value)"`,
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered create view missing %q", want)
		}
	}

	layout := NewLayout("datewu", "development")
	var fullBuf bytes.Buffer
	if err := view.FullPageRender(&fullBuf, layout); err != nil {
		t.Fatalf("Failed to render full create page: %v", err)
	}
	if !strings.Contains(fullBuf.String(), `href="/my/create"`) {
		t.Errorf("full page layout missing nav create link")
	}
}
