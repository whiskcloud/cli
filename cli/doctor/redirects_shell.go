//purity:shell

package doctor

import "context"

func LoadRedirects(ctx context.Context, dir string) (RedirectSet, []Finding, error) {
	r, err := read(ctx, dir)
	if err != nil {
		return RedirectSet{}, nil, err
	}
	derived := withRedirects(derive(r))
	found, unread := manifestUnread(derived)
	if unread {
		return RedirectSet{}, found, nil
	}
	return derived.parsed.redirects.set, w110(derived, Context{}).findings, nil
}
