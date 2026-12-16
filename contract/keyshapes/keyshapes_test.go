package keyshapes

import "testing"

func TestTextMasksLiveCredentialsAndLeavesTheRest(t *testing.T) {
	testKey := "test key sk_test_" + "51HxQ2eZvKYlo2C0aBcDeFgHiJ stays"
	publishable := "publishable pk_live_" + "51HxQ2eZvKYlo2C0aBcDeFgHiJ stays"
	cases := []struct{ in, want string }{
		{"charge with sk_live_" + "51HxQ2eZvKYlo2C0aBcDeFgHiJ ok", "charge with [REDACTED:stripe_key] ok"},
		{"restricted rk_live_" + "abcdefghijklmnopqrstu", "restricted [REDACTED:stripe_key]"},
		{testKey, "test key [REDACTED:stripe_test_key] stays"},
		{"agent whsk_agent_" + "abcdefgh12345678 done", "agent [REDACTED:whisk_token] done"},
		{"jwt eyJ" + "hbGciOiJI.eyJzdWIiOjEy.c2lnbmF0dXJl end", "jwt [REDACTED:jwt] end"},
		{"key -----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY----- end", "key [REDACTED:private_key] end"},
		{"Authorization: Bearer " + "abcdefghijklmnop", "Authorization: Bearer [REDACTED:bearer]"},
		{"db postgres://app:" + "hunter2hunter2@db:5432/x", "db postgres://app:[REDACTED:url_password]@db:5432/x"},
		{"redis://:" + "s3cretpass@cache", "redis://:[REDACTED:url_password]@cache"},
		{"mail re_" + "12345678_abcdefghijklmnop", "mail [REDACTED:resend_key]"},
		{"see https://example.com/a@b", "see https://example.com/a@b"},
		{publishable, publishable},
		{"secret=whsec_" + "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "secret=[REDACTED:stripe_webhook_secret]"},
		{"token ghp_" + "aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789", "token [REDACTED:github_token]"},
		{"pat github_pat_" + "11ABCDEFG0123456789_abcdefghijklmnopqrstuvwxyz", "pat [REDACTED:github_token]"},
		{"aws AKIA" + "IOSFODNN7EXAMPLE used", "aws [REDACTED:aws_access_key] used"},
		{"slack xoxb-" + "1234567890-abcdefghij", "slack [REDACTED:slack_token]"},
		{"Bearer sk-ant-" + "api03-abcdefghijklmnopqrstuvwxyz", "Bearer [REDACTED:anthropic_key]"},
		{"key sk-proj-" + "abcdefghijklmnopqrstuvwxyz0123456789", "key [REDACTED:openai_key]"},
		{"maps AIza" + "SyD-abcdefghijklmnopqrstuvwxyz01234", "maps [REDACTED:google_api_key]"},
		{"mail SG." + "abcdefghijklmnop.qrstuvwxyz012345678", "mail [REDACTED:sendgrid_key]"},
		{"order sk-12 shipped to the desk", "order sk-12 shipped to the desk"},
		{"nothing secret here", "nothing secret here"},
	}
	for _, tc := range cases {
		if got := Text(tc.in); got != tc.want {
			t.Errorf("Text(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsNamesOneShape(t *testing.T) {
	live := "sk_live_" + "51HxQ2eZvKYlo2C0aBcDeFgHiJ"
	if !Is("stripe_key", live) || Is("stripe_key", "sk_test_"+"51HxQ2eZvKYlo2C0aBcDeFgHiJ") || Is("github_token", live) || Is("no_such_shape", live) {
		t.Error("Is does not tell a live Stripe key by its shape alone")
	}
}

func TestCountSaysHowManyWereMasked(t *testing.T) {
	out, n := Count("a sk_live_" + "51HxQ2eZvKYlo2C0aBcDeFgHiJ and ghp_" + "aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789 and none")
	if n != 2 || out != "a [REDACTED:stripe_key] and [REDACTED:github_token] and none" {
		t.Errorf("Count = %q, %d", out, n)
	}
}
