package main

import (
	"encoding/base32"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLegacyAuthMigrationAndMultipleAccounts(t *testing.T) {
	dir := t.TempDir()
	pw := "existing migrated password"
	_, err := makePassword(filepath.Join(dir, "beheer.json"), pw)
	must(t, err)
	a, err := loadAuth(dir)
	must(t, err)
	if !a.matches("beheerder", pw) || a.users["beheerder"].Role != "admin" {
		t.Fatal("legacy admin login not migrated")
	}
	if _, err = os.Stat(filepath.Join(dir, "beheer.json")); err != nil {
		t.Fatal(err)
	}
	first, err := a.createUser("Kijker.1", "viewer")
	must(t, err)
	if len(first) < 30 || !a.matches("kijker.1", first) {
		t.Fatal("new user password was not stored correctly")
	}
	if _, err = a.createUser("beheerder", "viewer"); err == nil {
		t.Fatal("duplicate user accepted")
	}
	if err = a.setRole("beheerder", "viewer"); err == nil {
		t.Fatal("last administrator demoted")
	}
	if err = a.deleteUser("beheerder"); err == nil {
		t.Fatal("last administrator deleted")
	}
	b, err := loadAuth(dir)
	must(t, err)
	if !b.matches("beheerder", pw) || !b.matches("kijker.1", first) {
		t.Fatal("accounts did not survive restart")
	}
	if err = b.setRole("kijker.1", "admin"); err != nil {
		t.Fatal(err)
	}
	if err = b.setRole("beheerder", "viewer"); err != nil {
		t.Fatal(err)
	}
	if err = b.deleteUser("beheerder"); err != nil {
		t.Fatal(err)
	}
}

func TestTOTPStandardVectorAndReplayGuard(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	code, ok := totpCode(secret, 59/30)
	if !ok || code != "287082" {
		t.Fatalf("RFC 6238 vector: %s %v", code, ok)
	}
	now := time.Unix(59, 0)
	if step, ok := matchingTOTPStep(secret, "287082", now, -1); !ok || step != 1 {
		t.Fatalf("valid OTP rejected: %d %v", step, ok)
	}
	if _, ok := matchingTOTPStep(secret, "287082", now, 1); ok {
		t.Fatal("replayed OTP accepted")
	}
	if _, ok := matchingTOTPStep(secret, "000000", now, -1); ok {
		t.Fatal("invalid OTP accepted")
	}
}

func TestTOTPEnrollmentAndCLIStyleRecovery(t *testing.T) {
	dir := t.TempDir()
	a := newAuth(filepath.Join(dir, "beheer.json"))
	pw, err := a.createUser("beheerder", "admin")
	must(t, err)
	secret, _, err := a.setupTOTP("beheerder", pw)
	must(t, err)
	code, _ := totpCode(secret, time.Now().Unix()/30)
	must(t, a.enableTOTP("beheerder", code))
	info, ok := a.accountInfo("beheerder")
	if !ok || !info.TOTPEnabled {
		t.Fatal("2FA not enabled")
	}
	// A code in the next time window lets the current user explicitly disable 2FA.
	nextCode, _ := totpCode(secret, time.Now().Unix()/30+1)
	must(t, a.disableTOTP("beheerder", pw, nextCode))
	if _, err = a.resetLogin("beheerder"); err != nil {
		t.Fatal(err)
	}
	if a.users["beheerder"].TOTPEnabled || a.users["beheerder"].TOTPSecret != "" || a.users["beheerder"].PendingTOTP != "" {
		t.Fatal("reset did not clear 2FA state")
	}
	if a.authenticate("beheerder", pw, "") {
		t.Fatal("recovery unexpectedly preserved old password")
	}
}
