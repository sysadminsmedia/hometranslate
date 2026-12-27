package forge

import (
	"net/http"
	"testing"
)

func TestWebhook(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	// printf '{"ref":"refs/heads/main"}' | openssl dgst -sha256 -hmac s3cret
	const sig = "232a5e067b6a5aa567ed5a1d21a0dffaf6ef0eeecb6bd9bcf43b3d5ef3fc4f43"
	for _, h := range []http.Header{
		{"X-Hub-Signature-256": {"sha256=" + sig}, "X-Github-Event": {"push"}},
		{"X-Forgejo-Signature": {sig}, "X-Forgejo-Event": {"push"}},
		{"X-Gitea-Signature": {sig}, "X-Gitea-Event": {"push"}},
	} {
		if !VerifyWebhook(h, body, "s3cret") {
			t.Errorf("rejected a good signature: %v", h)
		}
		if VerifyWebhook(h, body, "other") || VerifyWebhook(h, append(body, ' '), "s3cret") || VerifyWebhook(h, body, "") {
			t.Errorf("accepted a bad signature: %v", h)
		}
		if b := PushedBranch(h, body); b != "main" {
			t.Errorf("branch %q", b)
		}
	}
	if VerifyWebhook(http.Header{}, body, "s3cret") {
		t.Error("accepted an unsigned delivery")
	}
}

func TestAPIAddress(t *testing.T) {
	for _, c := range [][4]string{
		{"github", "https://github.com/a/b.git", "https://api.github.com", "a/b"},
		{"github", "https://ghe.test/a/b", "https://ghe.test/api/v3", "a/b"},
		{"forgejo", "https://codeberg.org/a/b.git", "https://codeberg.org/api/v1", "a/b"},
		{"forgejo", "https://x.test/git/a/b", "https://x.test/git/api/v1", "a/b"},
	} {
		got, err := NewClient(c[0], c[1], "", "")
		if err != nil || got.api != c[2] || got.repo != c[3] {
			t.Errorf("%v: %+v %v", c, got, err)
		}
	}
}
