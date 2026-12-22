package whisk

import (
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/mediaplan"
)

const transcodeWindow = 6 * time.Hour

func isMediaType(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/")
}

func copyNames(copies map[string]string) []string {
	return slices.Concat(lo.Filter(mediaplan.Files(), func(n string, _ int) bool {
		_, ok := copies[n]
		return ok
	}))
}

func ffmpegSaid(out []byte, err error) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last
	}
	return err.Error()
}

func everyCopy() map[string]string {
	return lo.SliceToMap(mediaplan.Files(), func(n string) (string, string) { return n, "" })
}

func ffmpegMissing(name string) *output.Error {
	return output.New("FFMPEG_MISSING", name+" is not installed on this computer, and --transcode-locally runs it here.",
		"Install FFmpeg (https://ffmpeg.org/download.html, or brew install ffmpeg, or apt install ffmpeg), or leave out --transcode-locally for Whisk to transcode on its servers.", nil)
}
