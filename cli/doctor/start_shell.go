//purity:shell

package doctor

import (
	"slices"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/over"
)

func startRoots(r Repo) []startCommand {
	names := dockerfiles(r)
	built := len(names) > 0
	if built {
		return finalStartInstructions(names[0], r.parsed.dockerfile)
	}
	scripts, lines := packageScripts(r.Read("package.json"))
	return lo.FlatMap([]string{"prestart", "start"}, func(name string, _ int) []startCommand {
		text, ok := scripts[name]
		if !ok {
			return nil
		}
		return lineCommands("package.json", lines[name], text, nil)
	})
}

func walkStart(r Repo) []startCommand {
	return over.Fold(startRoots(r), startWalk{}, func(w startWalk, c startCommand) startWalk { return walkFrom(r, w, c, 0) }).found
}

func walkFrom(r Repo, w startWalk, c startCommand, depth int) startWalk {
	visit := w.visit(c, depth)
	if visit.ends {
		return visit.walk
	}
	return over.Fold(followed(r, c), visit.walk, func(w startWalk, n startCommand) startWalk { return walkFrom(r, w, n, depth+1) })
}

func finalStartInstructions(file string, ins []instruction) []startCommand {
	stage := finalStage(ins)
	env := stageEnv(stage)
	return slices.Concat(lo.Map(startInstructions(stage), func(in instruction, _ int) []startCommand { return instructionCommands(file, in, env) })...)
}

func instructionCommands(file string, in instruction, env map[string]string) []startCommand {
	form := formOf(in)
	switch form {
	case startsNothing:
		return nil
	case startsExec:
		return execCommands(file, in.Line, in.Args, env)
	case startsShell:
		return lineCommands(file, in.Line, in.Args[0], env)
	}
	return nil
}

func followed(r Repo, c startCommand) []startCommand {
	scripts, lines := packageScripts(r.Read("package.json"))
	run := lo.FlatMap(rePackageRun.FindAllStringSubmatch(c.Text, -1), func(m []string, _ int) []startCommand {
		return lo.FlatMap(scriptsNamed(m), func(n string, _ int) []startCommand {
			s, ok := scripts[n]
			if !ok {
				return nil
			}
			return lineCommands("package.json", lines[n], s, c.env)
		})
	})
	sourced := lo.FlatMap(reShellFile.FindAllString(c.Text, -1), func(p string, _ int) []startCommand {
		file, ok := repoPath(r, p)
		if !ok {
			return nil
		}
		return lo.Map(shellCommands(string(r.Read(file)), c.env), func(sc shellCommand, _ int) startCommand {
			return startCommand{File: file, Line: sc.Line, Text: sc.Text, env: c.env}
		})
	})
	return slices.Concat(run, sourced)
}

func execCommands(file string, line int, args []string, env map[string]string) []startCommand {
	script, shelled := execScript(args)
	if shelled {
		return lineCommands(file, line, script, env)
	}
	return execLine(file, line, args, env)
}

func lineCommands(file string, line int, text string, env map[string]string) []startCommand {
	return lo.Map(shellCommands(text, env), func(c shellCommand, _ int) startCommand {
		return startCommand{File: file, Line: line, Text: c.Text, env: env}
	})
}
