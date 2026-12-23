package config

import "testing"

func TestMigrateOnStartIsOptIn(t *testing.T) {
	t.Setenv("HUB_MIGRATE_ON_START", "")
	if Load().MigrateOnStart {
		t.Fatal("migrate on start must default to off")
	}
	t.Setenv("HUB_MIGRATE_ON_START", "true")
	if !Load().MigrateOnStart {
		t.Fatal("HUB_MIGRATE_ON_START=true was ignored")
	}
}
