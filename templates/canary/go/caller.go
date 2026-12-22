package main

type Caller struct{ Audience, UserID, Email, Agent, Request string }

func agentName(a *Agent) string {
	if a == nil {
		return ""
	}
	return a.Name
}

func callerOf(id Identity) Caller {
	return Caller{Audience: id.Audience, UserID: id.UserID, Email: id.Email, Agent: agentName(id.Agent), Request: id.RequestID}
}

var systemCaller = Caller{Audience: "system"}

func callerSettings(c Caller) (audience, userID string) {
	if c.Audience == "" {
		return "anonymous", c.UserID
	}
	return c.Audience, c.UserID
}
