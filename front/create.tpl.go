package front

import (
	"html/template"
	"io"
	"path/filepath"
)

var createTpl *template.Template
var createTplWithLayout *template.Template

func initCreate() error {
	createTpl = template.Must(template.New("create").ParseFiles(filepath.Join(rootDir, "create.html")))
	t, err := createTpl.Clone()
	if err != nil {
		return err
	}
	createTplWithLayout, err = t.AddParseTree("full create with layout", layoutTpl.Tree.Copy())
	if err != nil {
		return err
	}
	return nil
}

// CreateView holds template data for creating a Deployment or StatefulSet.
type CreateView struct {
	User      string
	Kind      string
	Namespace string
}

// Render renders only the main content fragment for HTMX swaps.
func (c CreateView) Render(w io.Writer) error {
	return createTpl.ExecuteTemplate(w, "content", c)
}

// FullPageRender renders the create view wrapped in the base layout.
func (c CreateView) FullPageRender(w io.Writer, l LayoutView) error {
	l.Content = c
	return l.render(w, createTplWithLayout)
}
