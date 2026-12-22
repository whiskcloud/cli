package contract

import (
	"embed"
	"regexp"
	"strings"

	"github.com/whisk-run/contract/over"
)

//go:embed skill/*.md
var skillFiles embed.FS

type SkillFile struct {
	Name string
	Text string
}

var skillPointer = regexp.MustCompile("(?m)^\\*\\*More in \\[`([a-z0-9-]+\\.md)`\\]\\(https://skill\\.whisk\\.run/([a-z0-9-]+\\.md)\\):\\*\\*.*$")

var skillList = readSkillFiles()

var SkillFiles = always(skillList)

func always(files []SkillFile) func() []SkillFile {
	return func() []SkillFile { return files }
}

func readSkillFiles() []SkillFile {
	return over.Map(skillPointer.FindAllStringSubmatch(Skill, -1), func(m []string) SkillFile {
		body, _ := skillFiles.ReadFile("skill/" + m[1])
		return SkillFile{Name: m[1], Text: string(body)}
	})
}

func SkillFileNamed(name string) (string, bool) {
	for _, f := range skillList {
		if f.Name == name {
			return f.Text, f.Text != ""
		}
	}
	return "", false
}

func skillFileBody(text string) string {
	parts := strings.SplitN(text, "\n", 5)
	if len(parts) < 5 {
		return ""
	}
	return strings.TrimRight(parts[4], "\n")
}

func FullSkill() string {
	return skillPointer.ReplaceAllStringFunc(Skill, func(line string) string {
		text, _ := SkillFileNamed(skillPointer.FindStringSubmatch(line)[1])
		return skillFileBody(text)
	})
}
