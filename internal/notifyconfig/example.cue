package notifyconfig

// example is a concrete #Config: one bot, one channel, one route.
example: #Config & {
	bots: alpha: {
		transport: "telegram"
		token_env: "TELEGRAM_BOT_TOKEN"
	}
	channels: devs: {
		bot: "alpha"
		chat_id: "-100"
	}
	routes: [{
		events: ["push", "ping"]
		refs: [
			{kind: "branch", name: "main"},
			{kind: "tag", name: "*"},
		]
		channel: "devs"
	}]
}
