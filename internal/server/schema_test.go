package server

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
)

// schemaOf gives a test a database schema of its own and returns its address.
func schemaOf(t *testing.T, dsn string) string {
	c, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	if _, err := c.Exec(t.Context(), `DROP SCHEMA IF EXISTS ht_server_test CASCADE; CREATE SCHEMA ht_server_test`); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", "ht_server_test")
	u.RawQuery = q.Encode()
	return u.String()
}
