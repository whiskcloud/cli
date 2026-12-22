package mediaplan

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

const (
	File1080   = "1080.mp4"
	File720    = "720.mp4"
	File480    = "480.mp4"
	FilePoster = "poster.jpg"
	FileAudio  = "audio.m4a"
)

const (
	KindVideo = "video"
	KindAudio = "audio"
)

const (
	MinThreads = 2
	MaxThreads = 12
)

type Probe struct {
	Streams []Stream `json:"streams"`
	Format  struct {
		Duration   string `json:"duration"`
		FormatName string `json:"format_name"`
	} `json:"format"`
}

type Stream struct {
	Index             int               `json:"index"`
	CodecType         string            `json:"codec_type"`
	CodecName         string            `json:"codec_name"`
	Profile           string            `json:"profile"`
	PixFmt            string            `json:"pix_fmt"`
	Channels          int               `json:"channels"`
	Width             int               `json:"width"`
	Height            int               `json:"height"`
	SampleAspectRatio string            `json:"sample_aspect_ratio"`
	AvgFrameRate      string            `json:"avg_frame_rate"`
	RFrameRate        string            `json:"r_frame_rate"`
	Duration          string            `json:"duration"`
	Tags              map[string]string `json:"tags"`
	SideData          []struct {
		Rotation float64 `json:"rotation"`
	} `json:"side_data_list"`
	Disposition struct {
		AttachedPic int `json:"attached_pic"`
		StillImage  int `json:"still_image"`
	} `json:"disposition"`
}

func ParseProbe(raw []byte) (Probe, error) {
	var p Probe
	if err := json.Unmarshal(raw, &p); err != nil {
		return Probe{}, fmt.Errorf("mediaplan: probe: %w", err)
	}
	return p, nil
}

type Output struct {
	Name        string
	ContentType string
	Args        []string
}

type Planned struct {
	Kind          string
	Width, Height int
	DurationMS    int64
	Outputs       []Output
}

var ErrNoMedia = errors.New("mediaplan: no video or audio stream")

func ProbeArgs(in, out string) []string {
	return []string{"-hide_banner", "-loglevel", "error", "-print_format", "json", "-show_format", "-show_streams", "-o", out, in}
}

func Threads(cores int, busy float64) int {
	if cores <= 0 {
		return MinThreads
	}
	idle := int(math.Floor(float64(cores) * (1 - min(max(busy, 0), 100)/100)))
	return max(MinThreads, min(idle, MaxThreads, cores))
}

func Plan(p Probe, allowed map[string]string, threads int, in, dir string) (Planned, error) {
	n := strconv.Itoa(max(1, threads))
	video, hasVideo := firstStream(p, isPicture)
	audio, hasAudio := firstStream(p, isSound)
	duration := durationMS(p, video, audio, hasVideo)
	if !hasVideo && !hasAudio {
		return Planned{}, ErrNoMedia
	}
	keep := func(o Output) bool { _, ok := allowed[o.Name]; return ok }

	if !hasVideo {
		return Planned{Kind: KindAudio, DurationMS: duration, Outputs: filter([]Output{{
			Name:        FileAudio,
			ContentType: "audio/mp4",
			Args:        slices.Concat(inputArgs(n, in), []string{"-map", streamRef(audio), "-map_metadata", "-1"}, audioArgs(audio), []string{"-movflags", "+faststart", dir + "/" + FileAudio}),
		}}, keep)}, nil
	}

	width, height := displayed(video)
	short := min(width, height)
	source := encoding{video: video, audio: audio, hasAudio: hasAudio, threads: n, in: in, dir: dir}
	variants := over.Keep([]variant{{File1080, 1080, "high"}, {File720, 720, "high"}, {File480, 480, "main"}}, func(v variant) bool {
		return v.name == File480 || short >= v.short
	})
	videos := over.Map(variants, func(v variant) Output { return source.copyOf(v) })
	return Planned{Kind: KindVideo, Width: width, Height: height, DurationMS: duration, Outputs: filter(slices.Concat(videos, []Output{source.poster(duration)}), keep)}, nil
}

type variant struct {
	name    string
	short   int
	profile string
}

type encoding struct {
	video, audio     Stream
	hasAudio         bool
	threads, in, dir string
}

func (e encoding) copyOf(v variant) Output {
	width, height := displayed(e.video)
	target := targetShort(v, width, height)
	w, h := scaled(width, height, target)
	return Output{
		Name:        v.name,
		ContentType: "video/mp4",
		Args: slices.Concat(inputArgs(e.threads, e.in), e.maps(), []string{"-map_metadata", "-1"}, e.picture(v.profile, target, w, h),
			e.sound(), []string{"-movflags", "+faststart", e.dir + "/" + v.name}),
	}
}

func targetShort(v variant, width, height int) int {
	if v.name == File480 {
		return min(v.short, even(min(width, height)))
	}
	return v.short
}

func (e encoding) maps() []string {
	if e.hasAudio {
		return []string{"-map", streamRef(e.video), "-map", streamRef(e.audio)}
	}
	return []string{"-map", streamRef(e.video)}
}

func (e encoding) sound() []string {
	if e.hasAudio {
		return audioArgs(e.audio)
	}
	return []string{"-an"}
}

func (e encoding) picture(profile string, target, w, h int) []string {
	fps := frameRate(e.video)
	if PlaysAsIs(e.video, fps, target) {
		return []string{"-c:v", "copy"}
	}
	return []string{"-vf", videoFilter(fps, target, w, h),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-profile:v", profile, "-pix_fmt", "yuv420p", "-threads", e.threads}
}

func (e encoding) poster(duration int64) Output {
	width, height := displayed(e.video)
	w, h := scaled(width, height, min(720, even(min(width, height))))
	return Output{
		Name:        FilePoster,
		ContentType: "image/jpeg",
		Args: slices.Concat([]string{"-hide_banner", "-nostdin", "-loglevel", "error", "-threads", e.threads}, seekArgs(duration), []string{"-i", e.in,
			"-map", streamRef(e.video), "-map_metadata", "-1", "-vf", fmt.Sprintf("scale=%d:%d,setsar=1", w, h),
			"-frames:v", "1", "-q:v", "3", "-update", "1", e.dir + "/" + FilePoster}),
	}
}

func seekArgs(duration int64) []string {
	if duration > 1000 {
		return []string{"-ss", "1"}
	}
	return nil
}

func isSound(s Stream) bool { return s.CodecType == "audio" }

func inputArgs(threads, in string) []string {
	return []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-threads", threads, "-filter_threads", threads, "-i", in}
}

func audioArgs(s Stream) []string {
	if s.CodecName == "aac" && s.Channels > 0 && s.Channels <= 2 {
		return []string{"-c:a", "copy"}
	}
	return []string{"-c:a", "aac", "-b:a", "128k", "-ac", "2"}
}

func PlaysAsIs(s Stream, fps float64, target int) bool {
	profiles := map[string]bool{"High": true, "Main": true, "Constrained Baseline": true, "Baseline": true}
	if s.CodecName != "h264" || s.PixFmt != "yuv420p" || !profiles[s.Profile] || turned(s) {
		return false
	}
	if num, den, ok := ratio(s.SampleAspectRatio); ok && num > 0 && den > 0 && num != den {
		return false
	}
	return min(s.Width, s.Height) == target && fps > 0 && fps <= float64(limitFor(target))
}

func videoFilter(fps float64, short, w, h int) string {
	limit := limitFor(short)
	scale := fmt.Sprintf("scale=%d:%d,setsar=1", w, h)
	if fps > float64(limit) {
		return fmt.Sprintf("fps=%d,%s", limit, scale)
	}
	return scale
}

func isPicture(s Stream) bool {
	return s.CodecType == "video" && s.Width > 0 && s.Height > 0 && s.Disposition.AttachedPic == 0 && s.Disposition.StillImage == 0
}

func firstStream(p Probe, ok func(Stream) bool) (Stream, bool) {
	for _, s := range p.Streams {
		if ok(s) {
			return s, true
		}
	}
	return Stream{}, false
}

func streamRef(s Stream) string { return "0:" + strconv.Itoa(s.Index) }

func displayed(s Stream) (int, int) {
	w, h := squareWidth(s), s.Height
	if quarterTurn(s) {
		return h, w
	}
	return w, h
}

func squareWidth(s Stream) int {
	if num, den, ok := ratio(s.SampleAspectRatio); ok && num > 0 && den > 0 && num != den {
		return int(math.Round(float64(s.Width) * float64(num) / float64(den)))
	}
	return s.Width
}

func quarterTurn(s Stream) bool {
	turns := int(math.Round(rotation(s)/90)) % 2
	return turns != 0
}

func turned(s Stream) bool { return int(math.Round(rotation(s)/90))%4 != 0 }

func rotation(s Stream) float64 {
	for _, d := range s.SideData {
		if d.Rotation != 0 {
			return d.Rotation
		}
	}
	tagged, _ := strconv.ParseFloat(s.Tags["rotate"], 64)
	return tagged
}

func scaled(width, height, target int) (int, int) {
	short, long := min(width, height), max(width, height)
	l := max(2, 2*int(math.Round(float64(long)*float64(target)/float64(short)/2)))
	if width <= height {
		return target, l
	}
	return l, target
}

func even(n int) int { return max(2, n-n%2) }

func frameRate(s Stream) float64 {
	for _, r := range []string{s.AvgFrameRate, s.RFrameRate} {
		if num, den, ok := ratio(r); ok && num > 0 && den > 0 {
			return float64(num) / float64(den)
		}
	}
	return 0
}

func ratio(v string) (int64, int64, bool) {
	a, b, ok := cutRatio(v)
	if !ok {
		return 0, 0, false
	}
	num, err1 := strconv.ParseInt(a, 10, 64)
	den, err2 := strconv.ParseInt(b, 10, 64)
	return num, den, err1 == nil && err2 == nil
}

func cutRatio(v string) (string, string, bool) {
	if a, b, ok := strings.Cut(v, "/"); ok {
		return a, b, true
	}
	return strings.Cut(v, ":")
}

func durationMS(p Probe, video, audio Stream, hasVideo bool) int64 {
	for _, d := range durations(p, video, audio, hasVideo) {
		if f, err := strconv.ParseFloat(d, 64); err == nil && f > 0 && f*1000 < math.MaxInt64 {
			return int64(math.Round(f * 1000))
		}
	}
	return 0
}

func durations(p Probe, video, audio Stream, hasVideo bool) []string {
	if hasVideo {
		return []string{p.Format.Duration, video.Duration, audio.Duration}
	}
	return []string{p.Format.Duration, audio.Duration}
}

func filter(outputs []Output, keep func(Output) bool) []Output {
	return append([]Output{}, over.Keep(outputs, keep)...)
}

func Check(name string, p Probe) error {
	video, hasVideo := firstStream(p, isPicture)
	audio, hasAudio := firstStream(p, isSound)
	mp4 := strings.Contains(p.Format.FormatName, "mp4")
	switch name {
	case FilePoster:
		return checkPoster(name, p)
	case FileAudio:
		switch {
		case !mp4:
			return fmt.Errorf("%s is not MP4 (M4A)", name)
		case hasVideo || !hasAudio:
			return fmt.Errorf("%s holds something other than one sound track", name)
		}
		return soundPlays(name, audio)
	}
	short, ok := map[string]int{File1080: 1080, File720: 720, File480: 480}[name]
	switch {
	case !ok:
		return fmt.Errorf("%s is not a copy Whisk keeps; the copies are %s", name, strings.Join(Files(), ", "))
	case !mp4:
		return fmt.Errorf("%s is not MP4", name)
	case !hasVideo:
		return fmt.Errorf("%s has no picture", name)
	}
	if err := checkPicture(name, video, short); err != nil {
		return err
	}
	if hasAudio {
		return soundPlays(name, audio)
	}
	return nil
}

func checkPoster(name string, p Probe) error {
	pic, ok := firstStream(p, func(s Stream) bool { return s.CodecType == "video" && s.Width > 0 && s.Height > 0 })
	switch {
	case !ok || pic.CodecName != "mjpeg":
		return fmt.Errorf("%s is not a JPEG picture", name)
	case min(pic.Width, pic.Height) > 720:
		return fmt.Errorf("%s is %dx%d; its short side is at most 720", name, pic.Width, pic.Height)
	}
	return nil
}

func checkPicture(name string, video Stream, kept int) error {
	fps := frameRate(video)
	short := shortSide(name, video, kept)
	if !PlaysAsIs(video, fps, short) {
		return fmt.Errorf("%s is %s %s %s %dx%d at %.4g fps; it must be H.264 (Baseline, Main or High) in yuv420p, with square pixels, unturned, its short side %d and at most %d fps",
			name, video.CodecName, video.Profile, video.PixFmt, video.Width, video.Height, fps, short, limitFor(short))
	}
	return nil
}

func shortSide(name string, video Stream, kept int) int {
	width, height := displayed(video)
	got := min(width, height)
	if name == File480 && got < 480 && got%2 == 0 && got > 0 {
		return got
	}
	return kept
}

func Files() []string { return []string{File1080, File720, File480, FilePoster, FileAudio} }

func soundPlays(name string, s Stream) error {
	if s.CodecName != "aac" || s.Channels < 1 || s.Channels > 2 {
		return fmt.Errorf("%s has %s sound in %d channels; it must be AAC in one or two", name, s.CodecName, s.Channels)
	}
	return nil
}

func limitFor(short int) int {
	if short >= 720 {
		return 60
	}
	return 30
}

func Provided(copies map[string]Probe) (Planned, error) {
	names := over.Keep(Files(), func(n string) bool { _, ok := copies[n]; return ok })
	if len(names) != len(copies) {
		for _, n := range slices.Sorted(maps.Keys(copies)) {
			if !slices.Contains(names, n) {
				return Planned{}, fmt.Errorf("%s is not a copy Whisk keeps; the copies are %s", n, strings.Join(Files(), ", "))
			}
		}
	}
	for _, n := range names {
		if err := Check(n, copies[n]); err != nil {
			return Planned{}, err
		}
	}
	_, audioOnly := copies[FileAudio]
	videos := over.Keep(names, func(n string) bool { return n == File1080 || n == File720 || n == File480 })
	_, poster := copies[FilePoster]
	switch {
	case audioOnly && len(names) == 1:
		p := copies[FileAudio]
		audio, _ := firstStream(p, isSound)
		d := durationMS(p, Stream{}, audio, false)
		return Planned{Kind: KindAudio, DurationMS: d, Outputs: outputs(names)}, nil
	case audioOnly:
		return Planned{}, errors.New("audio.m4a is the copy of a sound file and goes alone; a video's copies are its MP4s and its poster")
	case len(videos) == 0 || !poster:
		return Planned{}, errors.New("a video's copies are at least one of 1080.mp4, 720.mp4 and 480.mp4, and poster.jpg")
	}
	return providedVideo(names, videos, copies)
}

func providedVideo(names, videos []string, copies map[string]Probe) (Planned, error) {
	first := videoMS(copies[videos[0]])
	for _, n := range videos[1:] {
		if d := videoMS(copies[n]); math.Abs(float64(d-first)) > 1000 {
			return Planned{}, fmt.Errorf("%s runs %.1f s and %s %.1f s; the copies of one video run the same length", videos[0], float64(first)/1000, n, float64(d)/1000)
		}
	}
	video, _ := firstStream(copies[videos[0]], isPicture)
	width, height := displayed(video)
	return Planned{Kind: KindVideo, Width: width, Height: height, DurationMS: first, Outputs: outputs(names)}, nil
}

func videoMS(p Probe) int64 {
	video, _ := firstStream(p, isPicture)
	audio, _ := firstStream(p, isSound)
	return durationMS(p, video, audio, true)
}

func outputs(names []string) []Output {
	return over.Map(names, func(n string) Output { return Output{Name: n, ContentType: contentType(n)} })
}

func contentType(name string) string {
	switch name {
	case FilePoster:
		return "image/jpeg"
	case FileAudio:
		return "audio/mp4"
	}
	return "video/mp4"
}
