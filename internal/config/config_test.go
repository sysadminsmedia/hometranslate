package config

import (
	"strings"
	"testing"
)

func TestProjectSettings(t *testing.T) {
	good := ServerProject{Slug: "homebox", Git: "https://github.com/a/b.git"}
	if err := good.Validate(false); err != nil {
		t.Fatal(err)
	}
	if good.Forge != "github" || good.Branch != "main" || good.Deliver != DeliverOff {
		t.Fatalf("%+v", good)
	}
	for name, change := range map[string]func(*ServerProject){
		"a local folder":      func(p *ServerProject) { p.Git = "/etc" },
		"git's ext transport": func(p *ServerProject) { p.Git = "ext::sh -c id" },
		"an option":           func(p *ServerProject) { p.Git = "--upload-pack=id" },
		"a password":          func(p *ServerProject) { p.Git = "https://me:pw@github.com/a/b" },
		"a reserved slug":     func(p *ServerProject) { p.Slug = "admin" },
		"a slug with a path":  func(p *ServerProject) { p.Slug = "../x" },
		"a bundled path":      func(p *ServerProject) { p.Bundled = "../../etc" },
		"push without token":  func(p *ServerProject) { p.Deliver = DeliverPush },
		"pr onto main":        func(p *ServerProject) { p.Deliver, p.Token, p.DeliverBranch = DeliverPR, "t", "main" },
	} {
		p := good
		change(&p)
		if p.Validate(false) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	gh := SignIn{ID: GitHub, ClientID: "a", ClientSecret: "b"}
	if err := gh.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (&SignIn{ID: "sso", ClientID: "a", ClientSecret: "b"}).Validate(); err == nil || !strings.Contains(err.Error(), "issuer") {
		t.Fatal(err)
	}
}
