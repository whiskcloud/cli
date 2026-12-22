package stub

import (
	"fmt"

	"github.com/whisk-run/contract/cdnpurge"
	werrors "github.com/whisk-run/contract/errors"
)

func cdnPurgeProblem(paths []string) *werrors.Body {
	if len(paths) > cdnpurge.MaxPaths {
		e := werrors.New("INVALID_REQUEST", fmt.Sprintf("A purge names at most %d paths; this one named %d.", cdnpurge.MaxPaths, len(paths)),
			"Send the rest in another purge, end a path in * to drop everything under it, or send no paths to drop the whole copy.", nil)
		return &e
	}
	for _, p := range paths {
		if why := cdnpurge.PathProblem(p); why != "" {
			e := werrors.New("INVALID_REQUEST", fmt.Sprintf("The path %q %s.", p, why), "Give paths such as /entries/42 or /entries/*.", nil)
			return &e
		}
	}
	return nil
}
