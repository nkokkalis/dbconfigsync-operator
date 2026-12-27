package dbclient

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFetchConfigErrorsHidePassword(t *testing.T) {
	cases := []struct{ name, dbType, uri string }{
		{"redis bad escape", "redis", "redis://:Secret%zz@localhost:6379/0"},
		{"redis unencoded hash", "redis", "redis://:Secret#x@localhost:6379/0"},
		{"postgres bad escape", "postgres", "postgres://u:Secret%zz@localhost:5432/d"},
		{"postgres unencoded hash", "postgres", "postgres://u:Secret#x@localhost:5432/d"},
		{"mysql bad DSN", "mysql", "u:Secret@tcp(localhost:1/d"},
		{"mongodb bad escape", "mongodb", "mongodb://u:Secret%zz@localhost:27017"},
		{"mongodb unencoded hash", "mongodb", "mongodb://u:Secret#x@localhost:27017"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, err := FetchConfig(ctx, c.dbType, c.uri, `{"db":"a","collection":"b"}`)
			if err == nil {
				t.Fatal("expected an error")
			}
			if strings.Contains(err.Error(), "Secret") {
				t.Errorf("error leaks the password: %v", err)
			}
		})
	}
}
