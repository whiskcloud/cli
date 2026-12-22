package doctor

import "github.com/samber/lo"

func Check(r Repo, c Context) Report {
	manifestOK := r.HasManifest && r.ManifestErr == nil
	ran := lo.Map(ruleTable, func(rl rule, _ int) outcome { return ruleOutcome(rl, r, c, manifestOK) })
	return reportOf(ran, c)
}

func ruleOutcome(rl rule, r Repo, c Context, manifestOK bool) outcome {
	blocked := rl.blockedBy(manifestOK)
	if blocked {
		return skip(rl.id, "whisk.yaml is missing or invalid")
	}
	return withoutAllowed(r, rl.run(r, c))
}
