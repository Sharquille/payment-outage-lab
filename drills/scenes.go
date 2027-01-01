package drills

// The tools that the page can show. A case only gets the ones that it needs, and
// TestACaseShowsWhatItAsksFor compares the list with its texts.
const (
	toolTerminal    = "till"        // the card terminal
	toolReport      = "report"      // the card terminal's sales report
	toolSwitch      = "switch"      // the switch report
	toolShop        = "shop"        // the web shop
	toolMessages    = "messages"    // the card messages, in plain words
	toolLogs        = "logs"        // all logs in one list, with a search box
	toolSettings    = "settings"    // the settings, with a button that saves
	toolConnections = "connections" // who tried to reach whom
	toolFiles       = "files"       // the files in use, next to the approved ones
	toolPapers      = "papers"      // a list or a letter to read
	toolCodes       = "codes"       // what the response codes mean
	toolCommands    = "terminal"    // the command line
	toolPackets     = "packets"     // Wireshark
	toolKeys        = "keys"        // the recording, unlocked with the checkout's keys
	toolViews       = "views"       // the recording of one machine
	toolRouters     = "routers"     // how to get on the two routers
	toolRoutes      = "routes"      // commands for routes
	toolRules       = "firewalls"   // commands for firewall rules
)

// scene puts the learner somewhere: who they are, who is talking to them, and what
// lies on their desk.
type scene struct {
	You   string   // who the learner is today
	From  string   // who is talking
	When  string   // and how
	Fix   string   // what the repair is about, without saying where
	Tools []string // see above
	Parts []string // whose logs and settings are on the desk

	Files  compared // for toolFiles
	Papers []paper  // for toolPapers

	OnlyAnswers bool // nothing to repair
}

// paper is something to read that lies on the desk.
type paper struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

const (
	support  = "You work on the support desk of a payment processor. Practice Shop, a grocery store, is your customer."
	network  = "You look after the network of Practice Shop, a grocery store with one checkout, guest Wi-Fi and two internet lines."
	security = "You are the security analyst for Practice Shop and its payment processor."
	bankDesk = "You work in card operations at a bank. You see every sale that passes between your bank and Harbour Bank."
)

var scenes = map[string]scene{
	"one-sale":           {Tools: []string{toolTerminal, toolReport, toolSwitch, toolLogs}},
	"read-a-message":     {Tools: []string{toolMessages}},
	"where-the-pin-goes": {Tools: []string{toolTerminal, toolMessages, toolLogs}},
	"no-answer":          {Tools: []string{toolReport, toolMessages, toolLogs}},
	"follow-the-money":   {Tools: []string{toolSwitch}},
	"what-a-thief-wants": {Tools: []string{toolConnections, toolLogs, toolSettings}, Parts: threeParts},

	"one-or-two": {Tools: []string{toolTerminal, toolMessages}},
	"is-it-you":  {Tools: []string{toolTerminal, toolShop, toolMessages}},

	"six-declines": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Saturday, 11:42, on the phone",
		Tools: []string{toolSwitch, toolCodes}, OnlyAnswers: true,
	},
	"big-orders": {
		You: support, From: "Maya, manager of Practice Shop", When: "Thursday, 15:20, on the phone",
		Fix:   "[[settings]] Put back what was agreed. The limit protects customers, so **don't just switch it off**.",
		Tools: []string{toolTerminal, toolMessages, toolLogs, toolCodes, toolSettings}, Parts: threeParts,
	},
	"wrong-kind-of-shop": {
		You: support, From: "Maya, manager of Practice Shop", When: "Friday, 09:05, by email",
		Fix:   "[[settings]] Make us the kind of shop that we are.",
		Tools: []string{toolTerminal, toolMessages, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"Merchant category codes", shopKinds}},
	},

	"only-small-taps": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Saturday, 12:10, on the phone",
		Fix:   "[[settings]] Make the card terminal ask for the PIN **before** the bank has to say no. Small sales should still work with a tap.",
		Tools: []string{toolTerminal, toolMessages, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"The bank's rules for taps", tapRules}},
	},
	"yes-on-the-phone": {
		You: support, From: "Maya, manager of Practice Shop", When: "Tuesday, 09:40, on the phone",
		Fix:   "[[settings]] Get the proof to the bank, and **keep asking the customers**.",
		Tools: []string{toolShop, toolMessages, toolLogs, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"The bank's rules for web shops", onlineRules}},
	},

	"nobody-signed-on": {
		You: support, From: "Maya, manager of Practice Shop", When: "Tuesday, 08:05, on the phone",
		Fix:   "The bank wrote to you before it moved. [[papers]] Do on your side what it asks, in [[settings]]",
		Tools: []string{toolTerminal, toolMessages, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"A letter from the bank", memberLetter}},
	},
	"only-when-quiet": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Wednesday, 15:35, on the phone",
		Fix:   "[[settings]] Keep the line awake, **from our side**. The bank won't change its rule for one customer.",
		Tools: []string{toolLogs, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"The bank's rules for lines", lineRules}},
	},
	"gone-at-once": {
		You: support, From: "Maya, manager of Practice Shop", When: "Wednesday, 11:20, by email",
		Fix:   "[[settings]] Make credit cards pay the way that was agreed.",
		Tools: []string{toolTerminal, toolMessages, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"The agreement with the shop", shopAgreement}},
	},
	"never-paid": {
		You: support, From: "Sam, the shop's bookkeeper", When: "Friday, 09:15, by email",
		Fix:   "[[settings]] Get the shop its money, for the **old sales and the new ones**.",
		Tools: []string{toolMessages, toolPapers, toolSettings}, Parts: threeParts,
		Papers: []paper{{"The bank's rules for holds", holdRules}},
	},

	"all-cards-offline": {
		You: support, From: "Maya, manager of Practice Shop", When: "Tuesday, 08:10, on the phone",
		Fix:   "[[settings]] One company knocks on a door with **nobody behind it**. Find out which door is the right one, and correct it. Look in **Addresses and files**.",
		Tools: []string{toolTerminal, toolConnections, toolLogs, toolSettings}, Parts: threeParts,
	},
	"bank-running-no-answer": {
		You: support, From: "Priya, your team lead", When: "Wednesday, 13:30, at your desk",
		Fix:   "[[settings]] The bank's program is there, but it does nothing. **Get it going again.**",
		Tools: []string{toolConnections, toolMessages, toolLogs, toolSettings}, Parts: threeParts,
	},
	"nothing-changed": {
		You: support, From: "Maya, manager of Practice Shop", When: "Monday, 07:02, on the phone",
		Fix:   "[[settings]] Three certificates lie ready, under Payment processor, in **Addresses and files**. Choose the right one. **Never switch the check off**: then anyone could pose as the payment processor.",
		Tools: []string{toolTerminal, toolConnections, toolLogs, toolSettings}, Parts: threeParts,
	},
	"one-kind-of-card": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Thursday, 10:15, on the phone",
		Fix:   "[[settings]] Give both companies **the same key** again. Look in **Addresses and files**.",
		Tools: []string{toolTerminal, toolMessages, toolLogs, toolSettings}, Parts: threeParts,
	},
	"where-is-my-money": {
		You: support, From: "Mrs. Alvarez, a customer", When: "Friday, 16:45, at the service counter",
		Tools: []string{toolReport, toolMessages, toolLogs}, OnlyAnswers: true,
	},
	"books-do-not-match": {
		You: support, From: "Sam, the shop's bookkeeper", When: "Monday, 09:30, by email",
		Fix:   "[[settings]] The rule is **$50 for one offline sale**. Make sure that it is followed again.",
		Tools: []string{toolReport, toolMessages, toolSettings}, Parts: threeParts,
	},

	"cards-in-plain-sight": {
		You: security, From: "Ruth, the auditor", When: "Tuesday, 10:00, in the meeting room",
		Fix:   "[[settings]] Encrypt that line. It has **two ends**, and both have to do something.",
		Tools: []string{toolTerminal, toolMessages, toolConnections, toolSettings}, Parts: threeParts,
	},
	"strange-sales": {
		You: security, From: "Ines, the bank's fraud team", When: "Wednesday, 22:18, on the phone",
		Fix:   "[[settings]] Shut them out, but **not by their name**. Anyone can type another name.",
		Tools: []string{toolMessages, toolLogs, toolSettings}, Parts: threeParts,
	},
	"everything-works": {
		You: security, From: "Ines, the bank's fraud team", When: "Thursday, 08:50, in a private call",
		Fix:   "[[settings]] Close the detour. Look in **Addresses and files**.",
		Tools: []string{toolMessages, toolSettings}, Parts: threeParts,
	},
	"only-online-customers": {
		You: security, From: "Ines, the bank's fraud team", When: "Monday, 14:05, on the phone",
		Fix:   "[[files]] Remove the thief's code. Then, in [[settings]], make sure that the next one can't send cards away either.",
		Tools: []string{toolShop, toolFiles, toolSettings}, Parts: threeParts,
		Files: compared{"web-shop", "web-shop-approved"},
	},

	"settings-refused": {
		You: support, From: "Maya, manager of Practice Shop", When: "Friday, 11:10, on the phone",
		Fix:   "[[files]] Give the card terminal settings that it can trust, **with its check still on**.",
		Tools: []string{toolTerminal, toolFiles, toolSettings}, Parts: withSettings,
		Files: compared{"certs/terminal-settings", "certs/terminal-settings/approved"},
	},

	"someone-elses-shop": {
		You: bankDesk, From: "Priya, your team lead", When: "Tuesday, 17:20, at your desk",
		Tools: []string{toolSwitch}, OnlyAnswers: true,
	},
	"turned-away": {
		You: bankDesk, From: "Priya, your team lead", When: "Wednesday, 10:30, at your desk",
		Fix:   "[[settings]] The switch chooses the bank by the **first digits** of the card. Find the line in its list that is wrong.",
		Tools: []string{toolTerminal, toolSwitch, toolMessages, toolSettings}, Parts: withSwitch,
	},
	"who-said-no": {
		You: bankDesk, From: "Daniel, Harbour Bank", When: "Friday, 08:20, on the phone",
		Fix:   "Harbour Bank told you about a change. [[papers]] Do on your side what it asks, in [[settings]]",
		Tools: []string{toolTerminal, toolSwitch, toolConnections, toolLogs, toolPapers, toolSettings}, Parts: withSwitch,
		Papers: []paper{{"A notice from Harbour Bank", harbourNotice}},
	},

	"after-the-tidy-up": {
		You: network, From: "Maya, manager of Practice Shop", When: "Monday, 08:25, on the phone",
		Fix:   "Let the shop back in, and **nobody else**.",
		Tools: []string{toolPackets, toolViews, toolCommands, toolRouters, toolRules}, Parts: []string{checkoutPart},
	},
	"the-spare-line": {
		You: network, From: "Maya, manager of Practice Shop", When: "Tuesday, 09:15, on the phone",
		Fix:   "Make the second line carry the payments.",
		Tools: []string{toolTerminal, toolPackets, toolViews, toolCommands, toolRouters, toolRoutes}, Parts: []string{checkoutPart},
	},
	"back-but-slow": {
		You: network, From: "Tom, cashier at Practice Shop", When: "Tuesday, 16:40, on the phone",
		Fix:   "Bring the payments back to the main line.",
		Tools: []string{toolTerminal, toolPackets, toolCommands, toolRouters, toolRoutes},
	},
	"opens-then-hangs": {
		You: network, From: "Maya, manager of Practice Shop", When: "Thursday, 09:50, on the phone",
		Fix:   "Make the payments fit through the line, or let the warning through.",
		Tools: []string{toolTerminal, toolPackets, toolViews, toolCommands, toolRouters, toolRules},
	},
	"the-guest-list": {
		You: network, From: "Maya, manager of Practice Shop", When: "Wednesday, 15:00, in her office",
		Fix:   "Keep the guests away from the card terminal, and leave the shop working.",
		Tools: []string{toolTerminal, toolCommands, toolRouters, toolRules},
	},
	"the-long-way-round": {
		You: network, From: "Priya, the payment processor", When: "Friday, 10:35, on the phone",
		Fix:   "Make our router refuse the false announcement.",
		Tools: []string{toolCommands, toolRouters, toolRoutes},
	},

	"morning-shift": {
		You: security, From: "The night shift's note", When: "Monday, 06:00, on your desk",
		Fix:   "[[settings]] Now close the hole that let the real ones in.",
		Tools: []string{toolReport, toolMessages, toolLogs, toolSettings}, Parts: threeParts,
	},
}
