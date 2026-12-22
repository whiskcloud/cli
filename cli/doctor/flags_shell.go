//purity:shell

package doctor

import "time"

func w150(r Repo, _ Context) outcome { return w150On(r, time.Now().UTC().Format(time.DateOnly)) }
