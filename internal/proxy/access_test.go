package proxy

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildAccessArgs(t *testing.T) {
	got := BuildAccessArgs("ssh-demo.example.net")
	want := []string{"access", "ssh", "--hostname", "ssh-demo.example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildAccessEnvCarriesSecretOnlyInEnvEntries(t *testing.T) {
	env := BuildAccessEnv("cid.access", "SECRET-XYZ")
	want := []string{"TUNNEL_SERVICE_TOKEN_ID=cid.access", "TUNNEL_SERVICE_TOKEN_SECRET=SECRET-XYZ"}
	if !reflect.DeepEqual(env, want) {
		t.Fatalf("got %v", env)
	}
	for _, e := range env {
		if !strings.Contains(e, "=") {
			t.Fatalf("env entry malformed: %q", e)
		}
	}
}
