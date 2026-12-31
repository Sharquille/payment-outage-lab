package drills

// The tools that the page can show. A case only gets the ones that it needs, and
// TestACaseShowsWhatItAsksFor compares the list with its texts.
const (
	toolTerminal = "till"      // the card terminal
	toolReport   = "report"    // the card terminal's sales report
	toolSwitch   = "switch"    // the switch report
	toolShop     = "shop"      // the web shop
	toolCodes    = "codes"     // what the response codes mean
	toolCommands = "terminal"  // the command line
	toolPackets  = "packets"   // Wireshark
	toolKeys     = "keys"      // the recording, unlocked with the checkout's keys
	toolViews    = "views"     // the recording of one machine
	toolRouters  = "routers"   // how to get on the two routers
	toolRoutes   = "routes"    // commands for routes
	toolRules    = "firewalls" // commands for firewall rules
)

// scene puts the learner somewhere: who they are, who is talking to them, and what
// lies on their desk.
type scene struct {
	You   string   // who the learner is today
	From  string   // who is talking
	When  string   // and how
	Find  string   // the heading of the second step
	Start string   // the first thing to do there
	Tools []string // see above
	Parts []string // whose logs and settings are on the desk

	OnlyAnswers bool // nothing to repair
}

const (
	support  = "You work on the support desk of a payment company. Practice Shop, a grocery store, is your customer."
	network  = "You look after the network of Practice Shop, a grocery store with one checkout, guest Wi-Fi and two internet lines."
	security = "You are the security analyst for Practice Shop and its payment company."
	bankDesk = "You work in card operations at a bank. You see every sale that passes between your bank and Harbour Bank."

	followIt = "Make a sale on the card terminal and see what the customer sees. Then follow that sale from the shop to the bank, and find the first place where it goes wrong."
)

var scenes = map[string]scene{
	"one-sale":           {Tools: []string{toolTerminal, toolReport, toolSwitch, toolCommands}},
	"read-a-message":     {Tools: []string{toolPackets}},
	"where-the-pin-goes": {Tools: []string{toolTerminal, toolPackets, toolCommands}},
	"no-answer":          {Tools: []string{toolReport, toolPackets, toolCommands}},
	"follow-the-money":   {Tools: []string{toolSwitch}},
	"what-a-thief-wants": {Tools: []string{toolPackets, toolCommands}},

	"six-declines": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Saturday, 11:42, on the phone",
		Find: "Help Tom with each customer", Start: "Find each sale in the switch report by its amount, and read its response code. Then choose what Tom should do.",
		Tools: []string{toolSwitch, toolCodes}, OnlyAnswers: true,
	},
	"big-orders": {
		You: support, From: "Maya, manager of Practice Shop", When: "Thursday, 15:20, on the phone",
		Start: "Be the cashier first. Sell something small and something big on the card terminal, and compare the two answers.",
		Tools: []string{toolTerminal, toolCodes, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"wrong-kind-of-shop": {
		You: support, From: "Maya, manager of Practice Shop", When: "Friday, 09:05, by email",
		Start: "Be the customer first. Pay with the Everyday card and with the Bank PIN card. One of them is refused.",
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{checkoutPart, companyPart},
	},

	"all-cards-offline": {
		You: support, From: "Maya, manager of Practice Shop", When: "Tuesday, 08:10, on the phone",
		Start: followIt,
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"bank-running-no-answer": {
		You: support, From: "Priya, your team lead", When: "Wednesday, 13:30, at your desk",
		Start: "Don't take anyone's word for it. Test the bank yourself, and watch whether it answers.",
		Tools: []string{toolPackets, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"nothing-changed": {
		You: support, From: "Maya, manager of Practice Shop", When: "Monday, 07:02, on the phone",
		Start: followIt,
		Tools: []string{toolTerminal, toolPackets, toolKeys, toolCommands}, Parts: []string{checkoutPart, companyPart},
	},
	"one-kind-of-card": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Thursday, 10:15, on the phone",
		Start: "Find the pattern. Pay with each of the three test cards, and see which one fails.",
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"where-is-my-money": {
		You: support, From: "Mrs. Alvarez, a customer", When: "Friday, 16:45, at the service counter",
		Find: "Prove what happened", Start: "Find her sale, and follow it until you know who has the money.",
		Tools: []string{toolReport, toolPackets, toolCommands}, OnlyAnswers: true,
	},
	"books-do-not-match": {
		You: support, From: "Sam, the shop's bookkeeper", When: "Monday, 09:30, by email",
		Find: "Find the money", Start: "Find the sale that the shop handed over but was never paid for.",
		Tools: []string{toolReport, toolPackets, toolCommands}, Parts: []string{checkoutPart},
	},

	"cards-in-plain-sight": {
		You: security, From: "Ruth, the auditor", When: "Tuesday, 10:00, in the meeting room",
		Find: "Find out if she is right", Start: "Be the stranger on the network. Look for the {amount} sale in the recording, and see how much you can read.",
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"strange-sales": {
		You: security, From: "Ines, the bank's fraud team", When: "Wednesday, 22:18, on the phone",
		Find: "Find out who it is", Start: "The sales are coming in right now. Watch them arrive, and look for what they have in common.",
		Tools: []string{toolPackets, toolCommands}, Parts: []string{companyPart},
	},
	"everything-works": {
		You: security, From: "Ines, the bank's fraud team", When: "Thursday, 08:50, in a private call",
		Find: "Find the leak", Start: "There is no error to look for. Check that each card message goes where it should, and nowhere else.",
		Tools: []string{toolPackets, toolCommands}, Parts: []string{companyPart, bankPart},
	},
	"only-online-customers": {
		You: security, From: "Ines, the bank's fraud team", When: "Monday, 14:05, on the phone",
		Find: "Find out how the cards get away", Start: "Be a customer in the web shop, and pay with a test card. It works. Then find out where else the card goes.",
		Tools: []string{toolShop, toolCommands}, Parts: []string{checkoutPart},
	},

	"refused-then-fine": {
		You: support, From: "Tom, cashier at Practice Shop", When: "Tuesday, 07:40, on the phone",
		Start: "Press \"Synchronize settings\" on the card terminal, and watch it fail and then work.",
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{checkoutPart, settingsPart},
	},
	"refused-then-fine-again": {
		You: support, From: "Bea, cashier at another store", When: "Thursday, 07:55, on the phone",
		Start: "Press \"Synchronize settings\" on the card terminal several times, a few seconds apart. Sometimes it fails first.",
		Tools: []string{toolTerminal, toolPackets, toolCommands}, Parts: []string{settingsPart},
	},
	"settings-refused": {
		You: support, From: "Maya, manager of Practice Shop", When: "Friday, 11:10, on the phone",
		Find: "Find out what the check caught", Start: "Press \"Synchronize settings\" on the card terminal. Then look at what the server really sent.",
		Tools: []string{toolTerminal, toolPackets, toolKeys, toolCommands},
	},

	"someone-elses-shop": {
		You: bankDesk, From: "Priya, your team lead", When: "Tuesday, 17:20, at your desk",
		Find: "Answer both calls", Start: "Look up the {amount} sale first. Then work out the total for the finance team.",
		Tools: []string{toolSwitch}, OnlyAnswers: true,
	},
	"turned-away": {
		You: bankDesk, From: "Priya, your team lead", When: "Wednesday, 10:30, at your desk",
		Start: "Pay with the Bank PIN card, which belongs to Harbour Bank. Then find that sale in the switch report.",
		Tools: []string{toolTerminal, toolSwitch, toolPackets, toolCommands}, Parts: []string{switchPart},
	},
	"who-said-no": {
		You: bankDesk, From: "Daniel, Harbour Bank", When: "Friday, 08:20, on the phone",
		Start: "Pay with the Bank PIN card, which belongs to Harbour Bank. Then find that sale in the switch report.",
		Tools: []string{toolTerminal, toolSwitch, toolPackets, toolCommands}, Parts: []string{switchPart, harbourPart},
	},

	"after-the-tidy-up": {
		You: network, From: "Maya, manager of Practice Shop", When: "Monday, 08:25, on the phone",
		Start: "Try to reach the payment company from the shop's own machine. Then find out how far your packets get.",
		Tools: []string{toolPackets, toolViews, toolCommands, toolRouters, toolRules}, Parts: []string{checkoutPart},
	},
	"the-spare-line": {
		You: network, From: "Maya, manager of Practice Shop", When: "Tuesday, 09:15, on the phone",
		Start: "The main line can't be repaired from here. Find out why the second one doesn't help.",
		Tools: []string{toolTerminal, toolPackets, toolViews, toolCommands, toolRouters, toolRoutes}, Parts: []string{checkoutPart},
	},
	"back-but-slow": {
		You: network, From: "Tom, cashier at Practice Shop", When: "Tuesday, 16:40, on the phone",
		Start: "Make a sale and count the time. Then find out which way it went.",
		Tools: []string{toolTerminal, toolPackets, toolCommands, toolRouters, toolRoutes},
	},
	"opens-then-hangs": {
		You: network, From: "Maya, manager of Practice Shop", When: "Thursday, 09:50, on the phone",
		Start: "The provider's tests passed, so look at what happens after the connection opens.",
		Tools: []string{toolTerminal, toolPackets, toolViews, toolCommands, toolRouters, toolRules},
	},
	"the-guest-list": {
		You: network, From: "Maya, manager of Practice Shop", When: "Wednesday, 15:00, in her office",
		Find: "Find out if she is right", Start: "Sit down where a guest sits, and try what a guest could try.",
		Tools: []string{toolTerminal, toolCommands, toolRouters, toolRules},
	},
	"the-long-way-round": {
		You: network, From: "Priya, the payment company", When: "Friday, 10:35, on the phone",
		Start: "Check what she says first. Which way do your sales really take?",
		Tools: []string{toolCommands, toolRouters, toolRoutes},
	},

	"morning-shift": {
		You: security, From: "The night shift's note", When: "Monday, 06:00, on your desk",
		Find: "Judge the alerts", Start: "Look up each alert, and find its whole story. Then decide: a real problem, or harmless?",
		Tools: []string{toolReport, toolPackets, toolCommands}, Parts: []string{companyPart},
	},
}
