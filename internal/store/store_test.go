package store

import (
	"os"
	"testing"

	"hometranslate/internal/config"
)

func TestSessionsEndWithTheirSignIn(t *testing.T) {
	url := os.Getenv("HT_TEST_DATABASE")
	if url == "" {
		t.Skip("HT_TEST_DATABASE is not set")
	}
	ctx := t.Context()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	v, err := OpenVault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const id = "store-test"
	clean := func() {
		_, _ = s.db.Exec(ctx, `DELETE FROM users WHERE provider = $1`, id)
		_ = s.DeleteSignIn(ctx, id)
	}
	clean()
	defer clean()
	save := func(name, issuer string) {
		if err := s.SaveSignIn(ctx, v, config.SignIn{ID: id, Name: name, Issuer: issuer, ClientID: "c", ClientSecret: "s"}); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func(issuer string, admin *bool) (*User, string) {
		u, err := s.SignIn(ctx, User{Provider: id, Issuer: issuer, Subject: "1", Login: "a", Name: "A", CommitEmail: "a@x"}, admin)
		if err != nil {
			t.Fatal(err)
		}
		token, err := s.NewSession(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return u, token
	}
	in := func(token string) bool { _, err := s.SessionUser(ctx, token); return err == nil }

	save("One", "https://one.test")
	yes := true
	first, token := signIn("https://one.test", &yes)
	if save("Renamed", "https://one.test"); !in(token) {
		t.Fatal("renaming a sign-in signed people out")
	}
	if save("Two", "https://two.test"); in(token) {
		t.Fatal("still signed in after the issuer changed")
	}
	// The same subject at another issuer is somebody else.
	second, token := signIn("https://two.test", nil)
	if second.ID == first.ID || second.Admin {
		t.Fatal("an account passed to another issuer")
	}
	if err := s.DeleteSignIn(ctx, id); err != nil || in(token) {
		t.Fatal("still signed in after the sign-in was removed", err)
	}
}
