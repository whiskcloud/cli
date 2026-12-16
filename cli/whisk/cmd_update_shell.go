//purity:shell

package whisk

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/release"
	"github.com/whisk-run/contract/run/runhttp"
)

func updateCmd(s *session) *cobra.Command {
	c := &cobra.Command{
		Use:   "update [--check] [--force]",
		Short: "Self-update from the platform, with checksum and signature verification",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			check, _ := cmd.Flags().GetBool("check")
			force, _ := cmd.Flags().GetBool("force")
			return s.selfUpdate(check, force)
		},
	}
	return withUpdateFlags(c)
}

func withUpdateFlags(c *cobra.Command) *cobra.Command {
	c.Flags().Bool("check", false, "report whether an update exists without installing it")
	c.Flags().Bool("force", false, "reinstall even when the versions match, or go back to an older release")
	return c
}

func (s *session) selfUpdate(check, force bool) error {
	base := s.releaseBase()
	text, err := s.fetchText(base + "/VERSION")
	if err != nil {
		return err
	}
	served := strings.TrimSpace(text)
	exe, err := s.executable()
	if err != nil {
		return err
	}
	signature := signatureState()
	result := updateResult(Version, served, exe, signature)
	plan, bad := updateAction(Version, served, force, check, sourceBuild)
	if plan.UpToDate {
		s.printer.Result(lo.Assign(result, map[string]any{"updated": false}), func(w io.Writer) {
			fmt.Fprintf(w, "whisk %s is up to date (%s).\n", Version, signature)
		})
		return nil
	}
	if plan.Available {
		s.printer.Result(lo.Assign(result, map[string]any{"updated": false, "available": true}), func(w io.Writer) {
			fmt.Fprintf(w, "whisk %s is available (running %s). Run whisk update to install it.\n", served, Version)
		})
		return nil
	}
	if bad != nil {
		return bad
	}
	return s.installRelease(base, exe, served, result, force)
}

func (s *session) installRelease(base, exe, served string, result map[string]any, force bool) error {
	sums, err := s.fetchText(base + "/SHA256SUMS")
	if err != nil {
		return err
	}
	signed, err := s.verifySums(base, []byte(sums))
	if err != nil {
		return err
	}
	stamp, stamped := release.ParseStamp(sums)
	bad := stampRefusal(base, release.CheckStamp(releasedAt(), signed, stamp, stamped, force), stamp, Version)
	if bad != nil {
		return bad
	}
	named := namedVersion(served, stamp, stamped)
	name := release.AssetName(runtime.GOOS, runtime.GOARCH)
	want, bad := wantedDigest(base, sums, name)
	if bad != nil {
		return bad
	}
	s.printer.Progress("downloading %s %s", name, named)
	data, err := s.fetchBytes(base + "/" + name)
	if err != nil {
		return err
	}
	bad = digestMismatch(name, want, data)
	if bad != nil {
		return bad
	}
	if err := s.install(exe, data, named); err != nil {
		return err
	}
	s.printer.Result(lo.Assign(result, map[string]any{"latest": named, "updated": true, "signature_verified": signed}), func(w io.Writer) {
		fmt.Fprintf(w, "Updated whisk %s → %s at %s (checksum ok, %s).\n", Version, named, exe, signatureWords(signed))
	})
	return nil
}

func (s *session) verifySums(base string, sums []byte) (bool, error) {
	keyed := ReleasePublicKey != ""
	if !keyed {
		s.printer.Progress("this build embeds no release key; verifying the checksum only")
		return false, nil
	}
	sig, err := s.fetchText(base + "/SHA256SUMS.sig")
	missing := isNotFound(err)
	if missing {
		return false, signatureRefusal(base, false, nil)
	}
	if err != nil {
		return false, err
	}
	ok, err := release.Verify(ReleasePublicKey, sums, sig)
	more := needsMLDSA(err, ReleasePublicKeyMLDSA)
	if more {
		err = release.VerifyMLDSA(ReleasePublicKeyMLDSA, sums)
	}
	bad := signatureRefusal(base, true, err)
	if bad != nil {
		return false, bad
	}
	return ok, nil
}

func (s *session) fetchText(url string) (string, error) {
	b, err := s.fetchBytes(url)
	return string(b), err
}

func (s *session) fetchBytes(url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "whisk-cli/"+Version+" ("+runtime.GOOS+")")
	secure := releaseAddress(url)
	bad := insecureRelease(url, secure)
	if bad != nil {
		return nil, bad
	}
	client := runhttp.Client(releaseFetch)
	client.CheckRedirect = api.SafeRedirect
	resp, err := client.Do(req)
	if err != nil {
		return nil, releaseUnreachable(url, err)
	}
	defer resp.Body.Close()
	var b []byte
	var readErr error
	wanted := releaseBodyWanted(resp.StatusCode)
	if wanted {
		b, readErr = io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	}
	failure := releaseFetchError(url, resp.StatusCode, readErr)
	if failure != nil {
		return nil, failure
	}
	return b, nil
}
