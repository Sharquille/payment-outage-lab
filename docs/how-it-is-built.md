# How it is built

This page is for people who want to look inside the lab, change it, or run one part on its own. To get it running, see the [project page](../README.md). To use it, see the [user manual](user-manual.pdf).

- [How it works](#how-it-works)
- [The card terminal on its own](#the-card-terminal-on-its-own)
- [Look at the packets](#look-at-the-packets)
- [What's in the repo](#whats-in-the-repo)
- [What it uses](#what-it-uses)
- [Limits](#limits)
- [Progress](#progress)

## How it works

```mermaid
flowchart LR
  pos["Checkout"] -->|"HTTPS, port 8443"| gateway["Payment processor"]
  gateway -->|"ISO 8583, port 5001"| bank["Bank"]
```

ISO 8583 is the message format card systems use.

Some drills add more parts:

```mermaid
flowchart LR
  pos["Checkout"] -->|"HTTPS"| gateway["Payment processor"]
  pos -.->|"signed settings, port 8445"| settings["Settings server"]
  gateway -->|"port 5010"| switch["Switch"]
  shop["Harbour Bank's shop"] --> switch
  switch -->|"port 5001"| bank["Our bank"]
  switch -->|"port 5003"| harbour["Harbour Bank"]
```

The switch reads the first digits of a card, sends the sale to the bank that issued it, and keeps a report with every response code and auth ID.

| Kind | Whose shop (acquirer) | Whose card (issuer) |
|---|---|---|
| on-us | Ours | Ours |
| them-on-us | Ours | Another bank's |
| us-on-them | Another bank's | Ours |

In one case, the card terminal fetches its limits from the settings server. The settings are signed when they are made, so the card terminal can tell if anyone changed them later. Everywhere else, the limits come from the checkout's own settings file.

- **No answer doesn't mean "no".** The bank may already have taken the money. The checkout saves a reversal, and keeps sending it until the bank confirms.
- **A crash is treated the same way.** Every sale is on the disk before it is sent. After a restart, a sale with no answer is reversed.
- **Repeats are safe.** Every sale has its own ID. The payment processor, the switch and the bank all recognise it, so sending a sale twice charges once.
- **A reversal can overtake its sale.** The bank remembers the reversal and refuses the sale if it turns up later.
- **The payment processor and bank share one open line.** When it is quiet, the payment processor asks "are you there?". No answer means the line is dead, so the next sale is told at once instead of waiting.
- **A yes isn't always a payment.** With one message (`0200`), the bank takes the money at once. With two, it first only holds the money (`0100`), and the payment processor captures it later (`0220`). What is still to capture is on the disk, so a restart loses nothing.
- **One ID follows the sale everywhere.** `scripts/trace.sh <sale ID>` shows any sale's journey as a table.

Each sale carries the fields that real terminals send: the shop, its merchant category code, how the card was read, and what the chip signed. A reversal names the message it undoes. The switch gives every message its own STAN, as real ones do, so the sale ID is the safe thing to search for. [The manual](user-manual.pdf) lists every field with its trade name, and Wireshark shows them in plain words.

The line to the bank uses Moov's [iso8583](https://github.com/moov-io/iso8583) and [iso8583-connection](https://github.com/moov-io/iso8583-connection), open-source Go libraries for card messages. In version 0.9.4 of iso8583-connection, a line that fails at the same moment as a sale times out can hang and never be reported as closed. `gateway/bankline.go` avoids this with its own time limit and its own reconnecting, and `gateway/bankline_test.go` forces the two to meet 100 times.

### Rules and records

The page links each case to the PCI DSS 4.0.1 rules it touches. After a repair it asks for a change record: why, what, effect on security, approval, test, and the way back to a safe state. No log or report holds a PIN or a full card number, and `tests` checks that. Recordings of the unencrypted bank line do show test card numbers, because finding them is part of a case.

### PINs

There are two kinds of card. All the test cards use PIN 1234.

| Card | Who checks the PIN | What the bank receives |
|---|---|---|
| `approve`, `decline` | The card's own chip | "The PIN was right", signed by the card |
| `bankpin` | The bank | The PIN, locked |

The PIN pad locks each PIN with a key it never uses again (AES DUKPT). The payment processor opens it and locks it again with a key it shares with the bank. Three wrong tries block the card.

### Selling with no internet

The card can approve a small sale itself. The checkout seals the sale so only the payment processor can read it, saves it, and sends it when the line returns. PINs are never saved.

| Limit | Amount | Set by |
|---|---|---|
| One sale | $50 | Checkout, `-offline-sale-limit` |
| All sales waiting to be sent | $200 | Checkout, `-offline-total-limit` |
| Offline sales in a row on one card | 5 sales or $100 | Card |

The bank can still say no when an offline sale arrives, for example if the account is empty. The customer has already left, so the store loses that money. The limits keep the loss small, and `pos list` shows each one as "not paid".

### Checkout commands

| Command | What it does |
|---|---|
| `pos pay` | Takes one payment |
| `pos shop` | Keeps taking payments |
| `pos till` | Opens the practice card terminal and the report as web pages |
| `pos cancel -id <sale ID>` | Reverses a sale |
| `pos send` | Sends offline sales and reversals now |
| `pos list` | Shows sales that aren't finished |

`pay` and `shop` also send anything waiting as soon as the bank answers a sale. `till` checks the line every 2 seconds, and sends anything waiting when it is up.

## The card terminal on its own

This runs only the checkout, the payment processor and the bank, on your computer:

```sh
scripts/card-terminal.sh
```

A card machine opens in your browser, with three test cards. Every PIN is 1234. Press Enter in the terminal to cut the line to the payment processor, and again to mend it.

1. Sell something. It is approved.
2. Cut the line and wait for the light to turn red.
3. Sell something under $50 with the everyday card. It is saved.
4. Mend the line. The report shows the offline sale being paid a few seconds later.

The report is the checkout's own record of its last 500 sales, and each sale opens to show its steps. Every start is a fresh one, so three wrong PINs only block a card until you stop the script.

### Without a browser

```sh
scripts/demo.sh
```

It takes a few seconds and shows:

| Situation | Result |
|---|---|
| Right PIN | Approved |
| Wrong PIN | Declined. Code 55 if the bank checked it; if the card did, the sale never leaves the checkout |
| Card with no money | Declined, code 51 |
| Line down, small sale | Saved on the disk, then sent when the line returns |
| Line down, sale over $50 | Refused |
| Line down, card whose PIN only the bank can check | Refused |
| Checkout killed in the middle of a sale | Reversed after the restart, and the money is returned |

## Look at the packets

To record while you use the card terminal or the demo, run this in a second terminal and press Ctrl-C when you're done. It saves the recording in `captures` and opens it in Wireshark:

```sh
scripts/packets.sh
```

It can also record a machine in EVE-NG and save the file on your computer. See [the network lab](../network/README.md#record-packets-from-your-computer).

Wireshark doesn't know this lab's card messages, so `packets/card-messages.lua` teaches it. The scripts load it for you. These filters are a good start:

| Filter | Shows |
|---|---|
| `card` | Every card message |
| `card.sale == "<sale ID>"` | One sale, from start to end |
| `card.code != "00"` | Answers that weren't "approved" |
| `card.amount == "$20.00"` | Sales of one amount |
| `tcp.flags.reset == 1` | Connections that were refused or cut off |
| `tls.handshake` | Encrypted connections being set up |

The drills can also open a recording with the checkout's keys, which lets Wireshark read the encrypted part. That only works because the practice card terminal writes its keys to a file. A real card terminal must never do that.

## What's in the repo

| Folder | What it holds |
|---|---|
| `pos` | The SDK a shop app calls to take a payment |
| `till` | The practice card terminal, the report, and the web shop's payment page |
| `gateway` | The payment processor |
| `cardswitch` | The switch and its report |
| `look` | The typefaces, colours and mark that the lab's own pages share |
| `bank` | The pretend bank |
| `cardmsg` | The ISO 8583 messages between the payment processor, the switch and the banks |
| `chip` | The pretend chip card |
| `pinlock` | Locks PINs at the checkout, re-locks them at the payment processor, opens them at the bank |
| `safefile` | Saves files so a crash can't leave half of one |
| `webguard` | Keeps other websites away from the card terminal and the switch report |
| `window` | Opens a terminal window on a Mac |
| `drills` | The lessons, the cases, their page and its tools. It holds the answers |
| `packets` | The card message decoder for Wireshark, and the recorder for EVE-NG |
| `cmd` | The programs you run, plus `labcert` (makes the certificate, keys and test cards) and `labfile` (writes the EVE-NG labs, and the machines' files for Docker) |
| `tests` | Sales run through all three parts over real connections |
| `network` | [The network lab](../network/README.md): router settings, addresses, test results and recordings |
| `desk` | The support desk's screen in EVE-NG |
| `docs` | [The user manual](user-manual.pdf), its source and its pictures, the set-up pages, this page, and the videos |

Run the tests with `go test -race ./...`.

## What it uses

[Help with the set-up](help.md#how-big-a-computer-you-need) says how big a computer each set-up needs. These are the numbers behind it, from 27 December 2026. "Most" is the highest while all 28 lessons and cases were solved.

| Machine | Between cases | Most | Limit |
|---|---|---|---|
| `desk` in Docker | 40 MB | 116 MB | 2 GB |
| `desk` in EVE-NG, with a browser | 470 to 560 MB | Not measured | 2 GB |
| A Linux router | 28 MB | 68 MB | 256 MB |
| A Cisco router | 4 GB | 4 GB | 4 GB |
| An internet provider | 30 MB | 49 MB | 256 MB |
| Each of the other seven | 3 to 9 MB | 16 MB | 64 MB |

Between cases, all twelve machines in Docker together use about 1% of one CPU core. The full Docker lab also solved one lesson and six cases on only two CPU cores, three of them network cases. The small one solved all 23 on one processor and 256 MB. On a recording of the largest size, checking an alarm took 6 seconds and 385 MB.

In Docker, no machine can use more than one CPU core. The two Cisco routers use about a fifth of a CPU core each, also when nothing happens. That is Cisco's own software, so stop the machines in EVE-NG when you're done.

### What it writes, and where that stops

While you work, a case writes a few megabytes at most. A case that you leave open keeps working, so its recording grows by 30 to 220 MB a day and its logs by up to 30 MB. Everything that grows has an end:

| What grows | Where it stops |
|---|---|
| The recordings of one case | At 200 MB for all of them together, or at 500,000 packets for one recorder. The page tells you |
| The log of each program | At 16 MB. It keeps its first lines and the newest ones, and says that it left some out |
| The checkout's keys for Wireshark | At 16 MB |
| The sales that each company remembers | At 30,000 for the payment processor, and at 10,000 for the switch and each bank. A full one refuses new sales and says why in its log. It doesn't forget old ones, because then the same sale could be charged twice |
| The payment processor's file of used sale IDs | It is written again, short, after 30,000 new lines |
| Your saved recordings, in `captures` | The Wireshark button and `scripts/packets.sh` refuse once the folder holds more than 1 GB. Only you delete them |
| A recording with `scripts/packets.sh` | At 200 MB. On the EVE-NG server it also ends after 12 hours |
| What the machines in EVE-NG say to Docker's log | At 1 MB for each payment machine and for the desk's own logs. `scripts/docker.sh` has a limit of 2 MB for every machine |

Together with the copies that Wireshark needs, one case never takes more than about 1 GB of disk. Between cases, the lab writes nothing.

These limits are there for a lab that is forgotten, not for you. In the busiest case, thieves make 5,000 sales an hour. They would need about six hours at that speed to reach the first limit. After one hour they slow down to two a minute, until you press Check. With its list full, the payment processor used 34 MB of its 64 MB.

### When you stop using it

- **A case that nobody uses stops by itself after 8 hours.** Its programs and recorders end, on every machine. The page says so, and has a button to start the case again. The logs, the recording and your record stay. Anything you press on the page counts as use. An open page, card terminal or command line doesn't.
- **A forgotten terminal closes too.** Docker leaves the shell of a closed window running. On the desk, a shell that waits for a command ends after 8 hours without typing.
- **Quitting cleans up.** With Ctrl-C or a closed window, every program that the lab started ends within a second, and the folder `drill-lab` is deleted. Your record and your saved recordings stay.
- **After a crash, nothing keeps running either.** The next case empties the folder.
- **A page in a hidden tab** stops asking for news, and catches up when you come back.
- **The thieves** in the security cases slow down after an hour.
- **`scripts/clean.sh` removes the rest**: the images in Docker, also older ones without a name, and the built programs. It shows the list first, and deletes nothing until you type `yes`.

If a machine stops answering, the lab gives up on it within about 40 seconds and says so. It works again as soon as the machine is back.

## Limits

- The bank keeps its records in memory, so a restart clears them, and balances go back to the start. After a restart, the payment processor still knows which sale IDs were used, but not what the bank answered.
- Unless you switch them on, the payment processor doesn't check which store is calling, and its link to the bank isn't encrypted. `gateway -store-ca` and `gateway -bank-ca` do that, and the security drills use them.
- The switch keeps its report in memory, and it only shows what the banks would owe each other. It doesn't settle anything. Its report page has no sign-in. On your computer only you can open it, and in EVE-NG only the desk's own network can.
- The way auth IDs, routes and settings are made here is simpler than in a real card network.
- Real payment processors keep PIN keys inside a sealed hardware box (an HSM), and real PIN pads and cards protect their own keys. Here they are ordinary files made by `labcert`.
- The web shop runs in one lesson and two cases. It has no HTTPS, and its one order has a fixed price. 3-D Secure is much shorter here: there is no directory server and no separate bank app. The phone is part of the shop's page, and the test card's own key signs the customer's yes. The bank checks that proof, and it only fits that one order. The page only takes test cards, and nothing in it can reach a real website.
- The practice card terminal stands in for a real PIN pad. The PIN goes from the browser to the checkout unlocked, and in EVE-NG that is over the desk's own network. The card terminal has no sign-in either.
- The card's signature and offline limits are simplified. A real card also checks that an approval came from its bank.
- `labcert` replaces every key. Sales saved before that can't be sent afterwards. The card terminal counts them as lost, so they don't stop it from selling offline, and it keeps trying in case the old key comes back.
- A real server has no shell and no packet recorder. The machines here have both, so that you can look around.
- Nobody has measured yet how much people learn from it.
- This is a learning project. It isn't certified against PCI DSS or any other payment standard.

## Progress

1. **Payment path:** done.
2. **Network:** done. It runs on EVE-NG with two Cisco routers, a firewall and two internet lines.
3. **PINs and offline sales:** done. PINs are checked by the bank or by the card, and small sales carry on while the internet is down.
4. **Break it and record it:** done. Each part was broken in turn, and the store and the bank agreed on the money every time. See the [results and recordings](../network/README.md#test-results).
5. **Practice card terminal and report:** done.
6. **Lessons, cases, packets, terminal settings and a switch:** done.
7. **Everything in EVE-NG, with six network cases:** done.
8. **The EVE-NG lab in your own browser, and a user manual:** done.
9. **The full network in Docker, with Linux routers:** done.
10. **Cases about declined cards, and only the tools that a task needs:** done.
