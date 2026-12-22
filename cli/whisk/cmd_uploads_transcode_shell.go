//purity:shell

package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/mediaplan"
	"github.com/whisk-run/contract/run"
)

type transcodeFault struct {
	why, fix string
}

func transcodeHere(ctx context.Context, f uploadFile, tmp string, log io.Writer) (map[string]string, string, error) {
	ffmpeg, ffprobe, err := ffmpegHere()
	if err != nil {
		return nil, "", err
	}
	dir, err := os.MkdirTemp(tmp, "whisk-transcode-")
	if err != nil {
		return nil, "", output.New("INVALID_REQUEST", "Cannot make a folder for the copies: "+err.Error()+".", "Free some space in the temporary folder, or leave out --transcode-locally.", nil)
	}
	plan, fault := planTranscode(ctx, ffprobe, f, dir)
	if fault != nil {
		return discardTranscode(f, dir, *fault)
	}
	if unmade := makeCopies(ctx, ffmpeg, f, plan.Outputs, log); unmade != nil {
		return discardTranscode(f, dir, transcodeFault{unmade.Error(), "Install an FFmpeg built with libx264 (https://ffmpeg.org/download.html), or leave out --transcode-locally for Whisk to transcode it."})
	}
	copies := lo.SliceToMap(plan.Outputs, func(o mediaplan.Output) (string, string) { return o.Name, filepath.Join(dir, o.Name) })
	return copies, dir, nil
}

func discardTranscode(f uploadFile, dir string, fault transcodeFault) (map[string]string, string, error) {
	os.RemoveAll(dir)
	return nil, "", output.New("TRANSCODE_FAILED", "Cannot transcode "+f.name+" here: "+fault.why+".", fault.fix, map[string]any{"file": f.path})
}

func planTranscode(ctx context.Context, ffprobe string, f uploadFile, dir string) (mediaplan.Planned, *transcodeFault) {
	probePath := filepath.Join(dir, "probe.json")
	if out, err := run.Command(ctx, transcodeWindow, ffprobe, mediaplan.ProbeArgs(f.path, probePath)...).CombinedOutput(); err != nil {
		return mediaplan.Planned{}, &transcodeFault{"ffprobe could not read it (" + ffmpegSaid(out, err) + ")", "Check that it is a video or sound file, or leave out --transcode-locally for Whisk to try."}
	}
	raw, err := os.ReadFile(probePath)
	if err != nil {
		return mediaplan.Planned{}, &transcodeFault{err.Error(), "Run the same command again."}
	}
	probe, err := mediaplan.ParseProbe(raw)
	if err != nil {
		return mediaplan.Planned{}, &transcodeFault{err.Error(), "Check that it is a video or sound file."}
	}
	plan, err := mediaplan.Plan(probe, everyCopy(), min(runtime.NumCPU(), mediaplan.MaxThreads), f.path, dir)
	if err != nil {
		return mediaplan.Planned{}, &transcodeFault{"it has no video or sound FFmpeg can read", "Check that it is a video or sound file."}
	}
	return plan, nil
}

func makeCopies(ctx context.Context, ffmpeg string, f uploadFile, outputs []mediaplan.Output, log io.Writer) error {
	_, unmade := lo.MapErr(outputs, func(o mediaplan.Output, _ int) (string, error) {
		fmt.Fprintf(log, "transcode: %s to %s\n", f.name, o.Name)
		out, err := run.Command(ctx, transcodeWindow, ffmpeg, o.Args...).CombinedOutput()
		if err != nil {
			return "", errors.New("FFmpeg could not make " + o.Name + " (" + ffmpegSaid(out, err) + ")")
		}
		return o.Name, nil
	})
	return unmade
}

func ffmpegHere() (string, string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", "", ffmpegMissing("ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return "", "", ffmpegMissing("ffprobe")
	}
	return ffmpeg, ffprobe, nil
}

func sendCopies(s *session, client *api.Client, auth api.UploadAuthorisation, f uploadFile, log io.Writer) error {
	for _, name := range copyNames(f.copies) {
		form, ok := auth.Copies[name]
		if !ok {
			return output.New("PLATFORM_UNAVAILABLE", "The platform gave no form for the copy "+name+".",
				"Update the CLI with whisk update, then run the same whisk uploads add again.", map[string]any{"upload": auth.ID})
		}
		file, err := os.Open(f.copies[name])
		if err != nil {
			return output.New("INVALID_REQUEST", "Cannot read the copy "+name+": "+err.Error()+".", "Run the same whisk uploads add again.", nil)
		}
		unsent := s.postCopy(client, form, f.name, name, file, log)
		file.Close()
		if unsent != nil {
			return output.New("PLATFORM_UNAVAILABLE", f.name+"'s copy "+name+" did not upload: "+unsent.Error()+".",
				"Run the same whisk uploads add --transcode-locally again.", map[string]any{"file": f.path, "upload": auth.ID})
		}
	}
	return nil
}

func (s *session) postCopy(client *api.Client, form apitypes.UploadCopyForm, owner, name string, file *os.File, log io.Writer) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	fmt.Fprintf(log, "upload: %s's copy %s (%s)\n", owner, name, sizeMB(info.Size()))
	return client.PostUpload(s.ctx, api.UploadAuthorisation{URL: form.URL, Method: form.Method, Fields: form.Fields}, name, form.ContentType, file, info.Size(), nil)
}
