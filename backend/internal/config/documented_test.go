package config

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// Every setting can be found where people look for it, and can be set on the
// production server.
func TestEverySettingIsDocumented(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		raw, err := os.ReadFile("../../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	example, reference, server, serverExample := read("backend/.env.example"), read("docs/configuration.md"), read("deploy/compose.yaml"), read("deploy/env.example")
	// Fixed inside the image, or only useful in development.
	notOnServer := map[string]bool{"PORT": true, "ACCESS_TOKEN_TTL": true, "REFRESH_TOKEN_TTL": true, "RATE_LIMIT_REQUESTS": true, "RATE_LIMIT_WINDOW": true,
		"GOOGLE_AUTH_URL": true, "GOOGLE_TOKEN_URL": true, "WHATSAPP_BASE_URL": true}
	typ := reflect.TypeFor[Config]()
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("env"), ",")
		if name == "" {
			continue
		}
		if !regexp.MustCompile(`(?m)^(# )?` + name + `=`).MatchString(example) {
			t.Errorf("%s is missing from backend/.env.example", name)
		}
		if !strings.Contains(reference, "`"+name+"`") {
			t.Errorf("%s is missing from docs/configuration.md", name)
		}
		if !notOnServer[name] && !strings.Contains(server, "\n    "+name+": ") {
			t.Errorf("%s cannot be set in deploy/compose.yaml", name)
		}
	}
	// What the server's file offers is used, and the other way round.
	offered := map[string]bool{"CERTIFICATE_EMAIL": true, "COMPOSE_PROFILES": true} // read by deploy/temu and Compose
	for _, m := range regexp.MustCompile(`\$\{([A-Z0-9_]+)`).FindAllStringSubmatch(server, -1) {
		offered[m[1]] = true
		if m[1] != "VERSION" && !strings.Contains("\n"+serverExample, "\n"+m[1]+"=") {
			t.Errorf("deploy/compose.yaml reads %s, which deploy/env.example does not mention", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^([A-Z0-9_]+)=`).FindAllStringSubmatch(serverExample, -1) {
		if !offered[m[1]] {
			t.Errorf("deploy/env.example offers %s, which nothing reads", m[1])
		}
	}
}
