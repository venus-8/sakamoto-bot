package githubhook

import (
	"strings"
	"testing"

	"service/internal/transport"
)

func TestRenderCardMatchesMessage(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main","repository":{"full_name":"example/repo"},"sender":{"login":"octocat"}}`)
	want := Message("push", body, true)
	for _, name := range []string{"", "card"} {
		got, err := Render(name, true, "push", body)
		if err != nil {
			t.Fatalf("template %q: %v", name, err)
		}
		if got.HTML != want.HTML {
			t.Fatalf("template %q html\n got %q\nwant %q", name, got.HTML, want.HTML)
		}
	}
}

func TestRenderUnknownTemplate(t *testing.T) {
	const bodyText = `{"note":"body-must-stay-out"}`
	got, err := Render("nope", false, "push", []byte(bodyText))
	if err == nil {
		t.Fatal("missing error")
	}
	if got != (transport.Message{}) {
		t.Fatalf("message %+v", got)
	}
	if err.Error() != `unknown template "nope"` {
		t.Fatalf("error %q", err.Error())
	}
	if strings.Contains(err.Error(), "body-must-stay-out") {
		t.Fatal("error contains body")
	}
}
