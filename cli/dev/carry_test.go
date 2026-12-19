package dev

import (
	"strings"
	"testing"

	"github.com/whisk-run/contract/manifest"
)

func TestADevDatabaseOfTheMajorBeforeIsCarriedIntoTheNewOne(t *testing.T) {
	ports := Ports{Postgres: 50001, PgBouncer: 50002, Inngest: 50003}
	for _, tc := range []struct {
		yaml   string
		vector bool
	}{
		{"whisk: 1\nname: app\n", false},
		{"whisk: 1\nname: app\nextensions: [vector]\n", true},
	} {
		m, err := manifest.Parse([]byte(tc.yaml))
		if err != nil {
			t.Fatal(err)
		}
		c := BuildPlan(m, ports, 3002, false).Compose
		before, now := postgresImageOf(postgresMajor-1, tc.vector), postgresImageOf(postgresMajor, tc.vector)
		if strings.Contains(before, "::") || strings.Contains(now, "::") || strings.Contains(before, ":-pg") || strings.Contains(now, ":-pg") {
			t.Fatalf("%q: an image names no release: %s, %s", tc.yaml, before, now)
		}
		carry := strings.Index(c, "  postgres-carry:\n    image: "+before+"\n")
		server := strings.Index(c, "  postgres:\n    image: "+now+"\n")
		if carry < 0 || server < carry {
			t.Fatalf("%q: no carry on %s before the server on %s:\n%s", tc.yaml, before, now, c)
		}
		for _, want := range []string{
			"depends_on: {postgres-carry: {condition: service_completed_successfully}}",
			"pg_dump -U whisk --no-owner --no-privileges -d 'app'",
			"/docker-entrypoint-initdb.d/carried.sql",
		} {
			if !strings.Contains(c, want) {
				t.Errorf("%q: the compose lacks %s:\n%s", tc.yaml, want, c)
			}
		}
	}
}
