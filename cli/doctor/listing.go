package doctor

import (
	"fmt"

	"github.com/samber/lo"
)

func listingSkipped(r Repo, c Context) string {
	switch {
	case c.Validation != nil && c.Validation.Listing != nil:
		return ""
	case r.Binding == nil:
		return "the directory is not bound to an app, so the business's categories are unknown"
	case c.Validation != nil:
		return "the platform does not say the business's categories yet"
	}
	return "the platform was not asked, so the business's categories are unknown"
}

type listingField struct{ name, yaml, shown string }

func w160(r Repo, c Context) outcome {
	if why := listingSkipped(r, c); why != "" {
		return skip("W160", why)
	}
	fields := []listingField{{name: "title", yaml: r.Manifest.Title}, {name: "description", yaml: r.Manifest.Description}, {name: "category", yaml: r.Manifest.Category}}
	missing := lo.FilterMap(fields, func(f listingField, _ int) (string, bool) { return f.name, f.yaml == "" })
	if len(missing) == 0 {
		return outcome{}
	}
	msg := fmt.Sprintf("whisk.yaml has no %s, which the business's home lists the app by.", and(missing)) + categoryHint(r, c)
	return one("W160", manifestFile, yamlLine(r.ManifestNode, "/name"), msg)
}

func categoryHint(r Repo, c Context) string {
	if r.Manifest.Category != "" {
		return ""
	}
	if cats := c.Validation.Listing.Categories; len(cats) > 0 {
		return " The business's categories are " + quoted(cats) + "; use one of them unless none fits."
	}
	return " The business has no categories yet, so name one for what the app is for, such as Sales."
}

func w161(r Repo, c Context) outcome {
	if why := listingSkipped(r, c); why != "" {
		return skip("W161", why)
	}
	shown := c.Validation.Listing.Shown
	if shown == nil {
		return outcome{}
	}
	fields := []listingField{{"title", r.Manifest.Title, shown.Title}, {"description", r.Manifest.Description, shown.Description}, {"category", r.Manifest.Category, shown.Category}}
	return gathered(lo.Map(fields, func(f listingField, _ int) outcome {
		if !owned(c.Validation.Listing.Owned, f.name) || f.yaml == f.shown {
			return outcome{}
		}
		return one("W161", manifestFile, fieldLine(r, f.name), fmt.Sprintf("An owner set the %s on the business's home to %q, which stays; set %s: %q in whisk.yaml to match.", f.name, f.shown, f.name, f.shown))
	}))
}

func fieldLine(r Repo, name string) int {
	if line := yamlLine(r.ManifestNode, "/"+name); line != 0 {
		return line
	}
	return yamlLine(r.ManifestNode, "/name")
}

func owned(list []string, name string) bool {
	for _, n := range list {
		if n == name {
			return true
		}
	}
	return false
}

func quoted(names []string) string {
	return and(lo.Map(names, func(n string, _ int) string { return fmt.Sprintf("%q", n) }))
}
