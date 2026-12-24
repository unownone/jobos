package store

import (
	"context"
	"errors"
	"testing"
)

func TestMemoryFirebaseIdentity(t *testing.T) {
	db := NewMemory()
	ctx := context.Background()
	a := Account{ID: "a", Username: "firebase", PasswordHash: "legacy-hash"}
	u := User{ID: "u", AccountID: "a", Kind: "admin", Email: "verified@example.com", PasswordHash: "user-hash"}
	if err := db.CreateFirebaseAccount(ctx, a, u, "uid", false); err != nil {
		t.Fatal(err)
	}
	gotA, gotU, err := db.FirebaseUser(ctx, "uid")
	if err != nil || gotA.ID != "a" || gotA.PasswordHash != "" || gotU.ID != "u" || gotU.PasswordHash != "" {
		t.Fatalf("lookup=%+v %+v err=%v", gotA, gotU, err)
	}
	if linked, err := db.FirebaseLinked(ctx, "u"); err != nil || !linked {
		t.Fatalf("linked=%v err=%v", linked, err)
	}
	if uid, err := db.FirebaseUID(ctx, "u"); err != nil || uid != "uid" {
		t.Fatalf("firebase uid=%q err=%v", uid, err)
	}
	if _, err := db.FirebaseUID(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing firebase uid err=%v", err)
	}
	if err := db.CreateFirebaseAccount(ctx, Account{ID: "b"}, User{ID: "v", AccountID: "b", Email: "VERIFIED@example.com"}, "other", true); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate email err=%v", err)
	}
}

func TestMemoryLinkFirebaseRejectsLegacyEmailConflict(t *testing.T) {
	db := NewMemory()
	ctx := context.Background()
	if err := db.CreateAccount(ctx, Account{ID: "a", Username: "a"}, User{ID: "u", AccountID: "a", Kind: "admin", Email: "legacy@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateAccount(ctx, Account{ID: "b", Username: "b"}, User{ID: "v", AccountID: "b", Kind: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkFirebase(ctx, "v", "uid", "LEGACY@example.com"); !errors.Is(err, ErrConflict) {
		t.Fatalf("link err=%v", err)
	}
}
