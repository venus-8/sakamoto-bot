package notifyconfig

// #Config is the whole document. Keys of bots and channels are their ids.
// A channel names a bot. A route names a channel. transport is closed:
// slack is a later sender, not a value this schema accepts.
#Config: {
	// Key alias is the v0.18 postfix form. [ID=string] is rejected at language v0.18.
	// A field path bots[c.bot].id is not a label at v0.18. The dynamic label is
	// the same constraint: the named bot or channel must exist and its id is its key.
	bots: [string]~(ID,_): #Bot & {id: ID}
	channels: [string]~(ID,_): #Channel & {id: ID}
	routes: [...#Route]
	for _, c in channels {
		bots: (c.bot): id: c.bot
	}
	for r in routes {
		channels: (r.channel): id: r.channel
	}
}

#Bot: {
	id:        =~"^[a-z][a-z0-9-]*$"
	transport: "telegram"
	token_env: =~"^[A-Z][A-Z0-9_]*$"
}

#Channel: {
	id:      =~"^[a-z][a-z0-9-]*$"
	bot:     string
	chat_id: =~"^-?[0-9]+$"
}

// except is optional. A closed #Route rejects only and repos the same way.
#Route: close({
	events: [...#Event]
	refs?: [...#Ref]
	channel: string
	// A later template is another disjunct on this line, not a free string.
	template: *"card" | "card"
	// Omitted is false. true and false load. Any other value does not.
	image: *false | true
	except?: [...#Repo]
})

#Repo:  =~"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$"
#Event: =~"^[a-z][a-z0-9_]*$"
#Ref: {
	kind: "branch" | "tag"
	name: =~"^(\\*|[A-Za-z0-9._/-]+)$"
}
