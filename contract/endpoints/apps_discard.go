package endpoints

var (
	DiscardApp = New[None, None]("POST /v1/orgs/{org}/apps/{app}/discard")

	_ = public.Add(DiscardApp)
)
