package medialink

import "net/url"

func Address(raw string) (kind, id string, q url.Values, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return addressed(address{raw: raw, badURL: err})
	}
	values, err := url.ParseQuery(u.RawQuery)
	return addressed(address{raw: raw, path: u.Path, query: u.RawQuery, plain: plainPath(u), values: values, badArgs: err})
}
