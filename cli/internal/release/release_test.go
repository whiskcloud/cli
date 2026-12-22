package release

import (
	"errors"
	"strings"
	"testing"
)

func TestAssetNameAndSums(t *testing.T) {
	if AssetName("windows", "arm64") != "whisk_windows_arm64.exe" || AssetName("linux", "amd64") != "whisk_linux_amd64" {
		t.Fatal("asset names")
	}
	sums := ParseSums("ABCD  whisk_linux_amd64\n1234 *whisk_windows_amd64.exe\n\nnot a line\n")
	if sums["whisk_linux_amd64"] != "abcd" || sums["whisk_windows_amd64.exe"] != "1234" || len(sums) != 2 {
		t.Fatalf("sums %v", sums)
	}
	for _, tc := range []struct {
		cur, served string
		want        bool
	}{{"dev", "v1.2.0", true}, {"v1.2.0", "v1.2.0\n", false}, {"v1.2.0", "", false}, {"v1.2.0", "v1.3.0", true}} {
		if Newer(tc.cur, tc.served) != tc.want {
			t.Errorf("Newer(%q,%q) != %v", tc.cur, tc.served, tc.want)
		}
	}
}

func TestAReleaseSignedByEitherPinnedKeyIsAccepted(t *testing.T) {
	signer, _ := GenerateKey()
	next, _ := GenerateKey()
	stranger, _ := GenerateKey()
	data := []byte("abcd  whisk_linux_amd64\n")
	for _, c := range []struct {
		name     string
		by       Keypair
		pinned   []string
		verified bool
		refused  error
	}{
		{"the signer's", signer, []string{signer.Public, ""}, true, nil},
		{"the next key's, once it signs", next, []string{signer.Public, next.Public}, true, nil},
		{"the key before, still pinned second", signer, []string{next.Public, signer.Public}, true, nil},
		{"a key this build never pinned", stranger, []string{signer.Public, next.Public}, false, ErrBadSignature},
		{"the next key's on a build from before it", next, []string{signer.Public, ""}, false, ErrBadSignature},
		{"any key's on a build that pins none", signer, []string{"", ""}, false, nil},
	} {
		sig, _ := Sign(c.by.Private, data)
		ok, err := VerifyAny(c.pinned, data, sig)
		if ok != c.verified || !errors.Is(err, c.refused) {
			t.Errorf("%s: got %v %v", c.name, ok, err)
		}
	}
}

func TestSignAndVerify(t *testing.T) {
	kp, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("abcd  whisk_linux_amd64\n")
	sig, err := Sign(kp.Private, data)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := Verify(kp.Public, data, sig); !ok || err != nil {
		t.Fatalf("verify: %v %v", ok, err)
	}
	if ok, err := Verify(kp.Public, []byte("tampered"), sig); ok || !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered data verified: %v %v", ok, err)
	}
	if ok, err := Verify(kp.Public, data, "bm90IGEgc2ln"); ok || !errors.Is(err, ErrBadSignature) {
		t.Fatalf("garbage signature verified: %v %v", ok, err)
	}
	if ok, err := Verify("", data, sig); ok || err != nil {
		t.Fatalf("no key should be (false, nil): %v %v", ok, err)
	}
	for _, bad := range []string{"bm90IGEga2V5", "not base64!"} {
		if ok, err := Verify(bad, data, sig); ok || err == nil || errors.Is(err, ErrBadSignature) {
			t.Fatalf("Verify with public key %q: %v %v", bad, ok, err)
		}
	}
	if _, err := Sign("nope", data); err == nil {
		t.Fatal("a bad private key should be refused")
	}
}

func TestPublicKeyMatchesTheGeneratedPair(t *testing.T) {
	kp, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PublicKey(kp.Private + "\n")
	if err != nil || pub != kp.Public {
		t.Fatalf("PublicKey = %q, %v; want %q", pub, err, kp.Public)
	}
	if _, err := PublicKey("not a key"); err == nil {
		t.Fatal("PublicKey accepted a value that is not a key")
	}
}

func TestStamp(t *testing.T) {
	sums := "abc  whisk_linux_amd64\n" + StampLine(Stamp{Version: "git-1a2b", Released: 1700000000}) + "\n"
	st, ok := ParseStamp(sums)
	if !ok || st != (Stamp{Version: "git-1a2b", Released: 1700000000}) {
		t.Fatalf("ParseStamp = %+v, %v", st, ok)
	}
	if got := ParseSums(sums); len(got) != 1 || got["whisk_linux_amd64"] != "abc" {
		t.Fatalf("the stamp leaked into ParseSums: %v", got)
	}
	for _, bad := range []string{"", "# whisk v released soon", "# whisk v released 0", "whisk v released 5"} {
		if _, ok := ParseStamp(bad); ok {
			t.Errorf("ParseStamp(%q) found a stamp", bad)
		}
	}
}

func TestCheckStamp(t *testing.T) {
	newer, older := Stamp{"n", 200}, Stamp{"o", 100}
	cases := []struct {
		name            string
		released        int64
		signed, stamped bool
		st              Stamp
		force           bool
		want            Refusal
	}{
		{"newer signed release", 150, true, true, newer, false, ""},
		{"older signed release", 150, true, true, older, false, RefuseOlder},
		{"older with force", 150, true, true, older, true, ""},
		{"signed but unstamped", 150, true, false, Stamp{}, false, RefuseUnstamped},
		{"signed unstamped even with force", 150, true, false, Stamp{}, true, RefuseUnstamped},
		{"unsigned unstamped build without a key", 150, false, false, Stamp{}, false, ""},
		{"development build takes anything stamped", 0, true, true, older, false, ""},
		{"same build time", 100, true, true, older, false, ""},
	}
	for _, tc := range cases {
		if got := CheckStamp(tc.released, tc.signed, tc.st, tc.stamped, tc.force); got != tc.want {
			t.Errorf("%s: CheckStamp = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMLDSALine(t *testing.T) {
	kp, err := GenerateMLDSAKey()
	if err != nil {
		t.Fatal(err)
	}
	sums := "abc  whisk_linux_amd64\n# whisk v1 released 5\n"
	line, err := SignMLDSA(kp.Private, []byte(sums))
	if err != nil {
		t.Fatal(err)
	}
	signed := sums + line
	if err := VerifyMLDSA(kp.Public, []byte(signed)); err != nil {
		t.Fatalf("a signed SHA256SUMS fails: %v", err)
	}
	if ParseSums(signed)["whisk_linux_amd64"] != "abc" || len(ParseSums(signed)) != 1 {
		t.Error("the signature line is read as a checksum")
	}
	for _, bad := range []string{sums, strings.Replace(signed, "abc", "abd", 1), signed + "abd  whisk_linux_arm64\n"} {
		if VerifyMLDSA(kp.Public, []byte(bad)) == nil {
			t.Errorf("accepted %q", bad[:30])
		}
	}
	older, err := GenerateMLDSAKey()
	if err != nil {
		t.Fatal(err)
	}
	line2, err := SignMLDSA(older.Private, []byte(signed))
	if err != nil {
		t.Fatal(err)
	}
	both := signed + line2
	for _, key := range []string{kp.Public, older.Public} {
		if err := VerifyMLDSA(key, []byte(both)); err != nil {
			t.Errorf("a release signed by a new and an old key fails for one of them: %v", err)
		}
	}
	if VerifyMLDSA(kp.Public, []byte(strings.Replace(both, "abc", "abd", 1))) == nil {
		t.Error("a changed checksum passed under two signatures")
	}
}
