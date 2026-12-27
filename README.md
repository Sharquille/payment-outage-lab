# Payment outage lab

A payment network that breaks on purpose, so you can learn to find out why. It is a shop, two internet providers, two routers, a payment company, a switch and two banks, each on its own machine. It runs in EVE-NG with real Cisco routers, or in Docker with Linux ones.

Most labs teach networks, or security, or payments. Here one fault crosses all three. A wrong line in a router is also a red light on a till, a queue of customers, and money that somebody loses. Every network case asks you what broke, who couldn't pay, and who carries the loss.

Six lessons explain how a card payment works. Then 22 cases ask you to find a fault with logs, packets and router commands, repair it, and explain it to the person who complained. You don't need to know payments or security to start.

Everything here is made up. The card numbers are published test numbers, the money isn't real, and nothing connects to a live payment system.

[![A case begins: a complaint arrives, the till's light is red, one card pays offline, another can't pay, and the evidence is in the logs, settings and packets](docs/videos/case.gif)](docs/videos/case.mp4)

A case begins, on the same screen you get in EVE-NG. This preview is sped up. The [full video](docs/videos/case.mp4) takes about a minute, has captions instead of sound, and doesn't give the answer away.

**New here? Read the [user manual](docs/user-manual.pdf).** It takes you from an empty computer to your first solved case. This page is the short version, plus how the lab is built.

## Where it runs

| | What you get | What you need |
|---|---|---|
| **EVE-NG Pro** | Everything: 6 lessons and 22 cases, on 12 machines with a map | EVE-NG Pro, 11 GB of free memory, your own Cisco image, and Go on your computer. See [the network lab](network/README.md) |
| **EVE-NG Pro, small** | The 6 lessons and 16 of the cases, on one machine | EVE-NG Pro, 2 GB of free memory, and [Go](https://go.dev/dl/) on your computer to make the lab file |
| **Docker, full** | Everything, with Linux routers instead of Cisco ones, in your own browser | Docker 28 or later, 1 GB of free memory and about 3 GB of disk. Tested on Linux only, see [what that means](network/README.md#in-docker-without-eve-ng) |
| **Docker, small** | The same as small, in your own browser | Docker 28 or later |
| **Your computer** | The same as small, without Docker | A Mac or Linux, [Go](https://go.dev/dl/) 1.27.5 or later, [Wireshark](https://www.wireshark.org), `tcpdump` and `jq`. A recent Mac already has the last two |

It is the same lab everywhere. The six network cases need the routers, so only the two full ones have them.

In EVE-NG, start all the machines and click `desk`. Its screen has the lab's page, Wireshark and a terminal, so there is nothing to install.

To use the lab in EVE-NG from your own browser instead, from the project folder:

```sh
scripts/eve.sh <server>
```

`<server>` is the name you use to reach the EVE-NG server with `ssh`, without typing a password. [Work from your computer](network/README.md#work-from-your-computer) shows how to set that up.

**No EVE-NG?** Docker runs the same twelve machines. From the project folder:

```sh
scripts/docker.sh start
```

The first start builds the machines, which takes a few minutes and needs the internet. Then open `http://127.0.0.1:8090`. The script also prints how to open a terminal on the desk, and `stop` in place of `start` stops the lab and keeps your record. [The network lab in Docker](network/README.md#in-docker-without-eve-ng) says what is different.

For the small lab in Docker, which is one machine:

```sh
docker build --target desk -t payment-lab-desk:0.6.3 .
docker run --rm --name payment-lab -p 127.0.0.1:8090:8090 -p 127.0.0.1:8080:8080 -p 127.0.0.1:8092:8092 payment-lab-desk:0.6.3
```

Then open `http://127.0.0.1:8090`. Download the packets from the page to read them in Wireshark. `--rm` throws your progress away when you stop the lab, so download your case file first. For a terminal inside the lab, where you change its settings:

```sh
docker exec -it -u desk payment-lab sh
```

On your own computer, from the project folder:

```sh
scripts/drills.sh
```

A page opens in your browser. Recording packets needs permission. On a Mac, the ChmodBPF installer that comes with Wireshark gives you that. On Linux, run `sudo setcap cap_net_raw+ep "$(command -v tcpdump)"` once. Without it the lab still runs, but there are no packets to read.

## Lessons and cases

**New to card payments?** Start with the six lessons. Nothing is broken in them. You read a little, do something on the running system, and answer from what you see:

1. One sale, from tap to yes
2. Read a card message
3. Where the PIN goes
4. No answer isn't no
5. Follow the money
6. What a thief wants

[![Lesson 1: a sale at the till, the same sale in the logs, in Wireshark and in the switch report, and then the answers](docs/videos/lesson.gif)](docs/videos/lesson.mp4)

Lesson 1 from start to finish, sped up. The [full video](docs/videos/lesson.mp4) shows it at normal speed, with the waiting cut out.

**Ready for a case?** Pick one, and it breaks the running system. You get a complaint in the words of a store manager, a customer or an auditor. Then you:

1. Decide how urgent it is, before you start digging.
2. Look for evidence on the till, in the reports, in the logs and in the packets. One button opens the packets in Wireshark.
3. Repair it by changing the real settings files, or the real settings of a Cisco router.
4. Press Check. It asks what you found, and makes test sales to see if your repair works. A shortcut that leaves the system unsafe doesn't count.
5. In six of the cases, write an alarm that would catch it next time. It is a Wireshark filter, and the lab tests it on your own recording: how many bad sales did it catch, and how often did it raise a false alarm?
6. Write the update you would send to the person who complained, and compare it with an example.

Each case has four or five hints, from a gentle push to the full answer. "Surprise me" picks a case and hides its name, because real problems don't come with a title.

| Track | Cases | What you practise |
|---|---|---|
| Networks and servers | 3 | Finding which part is at fault, reading TCP, proving that it is or isn't the network |
| Payments | 3 | Response codes, PIN keys, cancels, offline losses |
| Security | 3 | Finding exposed card data, spotting fraud, encryption, certificates |
| Terminal settings | 3 | "Connection refused" that fixes itself, signatures, bad advice |
| The switch | 3 | Routing by card number, on-us and us-on-them, auth numbers, settlement, who sent a response code |
| The network (full lab) | 6 | Firewall rules, a backup line that must take over, routes, packet size, guest Wi-Fi, a false route. Each with its price for the shop |
| On shift | 1 | Six security alerts in one queue: which are real, which are harmless, and why |

The answers are in the `drills` folder, so don't read its code first.

## What you take away

"Your record" on the page lists what you have shown you can do. You can download it as a case file, with each complaint, its cause, and the update, change record and alarm you wrote. It is a practice record, not a certificate, and it gives away the answers.

Each solved case also shows where it fits in the lists that security teams use:

- Attacks: [MITRE ATT&CK](https://attack.mitre.org) and the [MITRE Fight Fraud Framework](https://ctid.mitre.org/fightfraud)
- Card security rules: [PCI DSS](https://www.pcisecuritystandards.org/document_library/) 4.0.1, by requirement number
- Jobs: the [NICE Framework](https://niccs.cisa.gov/tools/nice-framework) work roles

These links are this project's own reading. None of those organisations made or approved the lab.

The evidence is read with tools you will meet at work: Wireshark, `openssl`, `grep` and plain log files.

## The till on its own

This runs only the checkout, the payment company and the bank, on your computer:

```sh
scripts/till.sh
```

A card machine opens in your browser, with three test cards. Every PIN is 1234. Press Enter in the terminal to cut the line to the payment company, and again to mend it.

1. Sell something. It is approved.
2. Cut the line and wait for the light to turn red.
3. Sell something under $50 with the everyday card. It is saved.
4. Mend the line. The report shows the saved sale being paid a few seconds later.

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
| Checkout killed in the middle of a sale | Cancelled after the restart, and the money is returned |

## Look at the packets

To record while you use the till or the demo, run this in a second terminal and press Ctrl-C when you're done. It saves the recording in `captures` and opens it in Wireshark:

```sh
scripts/packets.sh
```

It can also record a machine in EVE-NG and save the file on your computer. See [the network lab](network/README.md#record-packets-from-your-computer).

Wireshark doesn't know this lab's card messages, so `packets/card-messages.lua` teaches it. The scripts load it for you. These filters are a good start:

| Filter | Shows |
|---|---|
| `card` | Every card message |
| `card.sale == "<sale ID>"` | One sale, from start to end |
| `card.code != "00"` | Answers that weren't "approved" |
| `card.amount == "$20.00"` | Sales of one amount |
| `tcp.flags.reset == 1` | Connections that were refused or cut off |
| `tls.handshake` | Encrypted connections being set up |

The drills can also open a recording with the checkout's keys, which lets Wireshark read the encrypted part. That only works because the practice till writes its keys to a file. A real till must never do that.

## How it works

```mermaid
flowchart LR
  pos["Checkout"] -->|"HTTPS, port 8443"| gateway["Payment company"]
  gateway -->|"ISO 8583, port 5001"| bank["Bank"]
```

ISO 8583 is the message format card systems use.

Some drills add more parts:

```mermaid
flowchart LR
  pos["Checkout"] -->|"HTTPS"| gateway["Payment company"]
  pos -.->|"signed settings, port 8445"| settings["Settings server"]
  gateway -->|"port 5010"| switch["Switch"]
  shop["Harbour Bank's shop"] --> switch
  switch -->|"port 5001"| bank["Our bank"]
  switch -->|"port 5003"| harbour["Harbour Bank"]
```

The switch reads the first digits of a card, sends the sale to the bank that issued it, and keeps a report with every response code and auth number.

| Kind of sale | Whose shop | Whose card |
|---|---|---|
| on-us | Ours | Ours |
| them-on-us | Ours | Another bank's |
| us-on-them | Another bank's | Ours |

In the cases about terminal settings, the till fetches its limits from the settings server. The settings are signed when they are made, so the till can tell if anyone changed them later. Everywhere else, the limits come from the checkout's own settings file.

- **No answer doesn't mean "no".** The bank may already have taken the money. The checkout saves a cancel, and keeps sending it until the bank confirms.
- **A crash is treated the same way.** Every sale is on the disk before it is sent. After a restart, a sale with no answer is cancelled.
- **Repeats are safe.** Every sale has its own ID. The payment company, the switch and the bank all recognise it, so sending a sale twice charges once.
- **A cancel can overtake its sale.** The bank remembers the cancel and refuses the sale if it turns up later.
- **The payment company and bank share one open line.** When it is quiet, the payment company asks "are you there?". No answer means the line is dead, so the next sale is told at once instead of waiting.
- **One ID follows the sale everywhere.** `scripts/trace.sh <sale ID>` shows any sale's journey as a table.

Each sale carries the fields that real terminals send: the shop, the kind of shop, how the card was read, and what the chip signed. A cancel names the message it undoes. The switch gives every message its own trace number, as real ones do, so the sale ID is the safe thing to search for. [The manual](docs/user-manual.pdf) lists every field with its trade name, and Wireshark shows them in plain words.

The line to the bank uses Moov's [iso8583](https://github.com/moov-io/iso8583) and [iso8583-connection](https://github.com/moov-io/iso8583-connection), open-source Go libraries for card messages. In version 0.9.4 of iso8583-connection, a line that fails at the same moment as a sale times out can hang and never be reported as closed. `gateway/bankline.go` avoids this with its own time limit and its own reconnecting, and `gateway/bankline_test.go` forces the two to meet 100 times.

### Rules and records

The page links each case to the PCI DSS 4.0.1 rules it touches. After a repair it asks for a change record: why, what, effect on security, approval, test, and the way back to a safe state. No log or report holds a PIN or a full card number, and `tests` checks that. Recordings of the unencrypted bank line do show test card numbers, because finding them is part of a case.

### PINs

There are two kinds of card. All the test cards use PIN 1234.

| Card | Who checks the PIN | What the bank receives |
|---|---|---|
| `approve`, `decline` | The card's own chip | "The PIN was right", signed by the card |
| `bankpin` | The bank | The PIN, locked |

The PIN pad locks each PIN with a key it never uses again (AES DUKPT). The payment company opens it and locks it again with a key it shares with the bank. Three wrong tries block the card.

### Selling with no internet

The card can approve a small sale itself. The checkout seals the sale so only the payment company can read it, saves it, and sends it when the line returns. PINs are never saved.

| Limit | Amount | Set by |
|---|---|---|
| One sale | $50 | Checkout, `-offline-sale-limit` |
| All sales waiting to be sent | $200 | Checkout, `-offline-total-limit` |
| Offline sales in a row on one card | 5 sales or $100 | Card |

The bank can still say no when a saved sale arrives, for example if the account is empty. The customer has already left, so the store loses that money. The limits keep the loss small, and `pos list` shows each one as "not paid".

### Checkout commands

| Command | What it does |
|---|---|
| `pos pay` | Takes one payment |
| `pos shop` | Keeps taking payments |
| `pos till` | Opens the practice till and the report as web pages |
| `pos cancel -id <sale ID>` | Cancels a sale |
| `pos send` | Sends saved sales and cancels now |
| `pos list` | Shows sales that aren't finished |

`pay` and `shop` also send anything waiting as soon as the bank answers a sale. `till` checks the line every 2 seconds, and sends anything waiting when it is up.

## What's in the repo

| Folder | What it holds |
|---|---|
| `pos` | The SDK a shop app calls to take a payment |
| `till` | The practice till and the report |
| `gateway` | The payment company |
| `cardswitch` | The switch and its report |
| `bank` | The pretend bank |
| `cardmsg` | The ISO 8583 messages between the payment company, the switch and the banks |
| `chip` | The pretend chip card |
| `pinlock` | Locks PINs at the checkout, re-locks them at the payment company, opens them at the bank |
| `safefile` | Saves files so a crash can't leave half of one |
| `webguard` | Keeps other websites away from the till and the switch report |
| `drills` | The lessons, the drills and their page. It holds the answers |
| `packets` | The card message decoder for Wireshark, and the recorder for EVE-NG |
| `cmd` | The programs you run, plus `labcert` (makes the certificate, keys and test cards) and `labfile` (writes the EVE-NG labs, and the machines' files for Docker) |
| `tests` | Sales run through all three parts over real connections |
| `network` | [The network lab](network/README.md): router settings, addresses, test results and recordings |
| `desk` | The support desk's screen in EVE-NG |
| `docs` | [The user manual](docs/user-manual.pdf), its source and its pictures, and the two videos |

Run the tests with `go test -race ./...`.

## Limits

- The bank and payment company keep their records in memory, so a restart clears them. If the bank restarts, balances go back to the start.
- Unless you switch them on, the payment company doesn't check which store is calling, and its link to the bank isn't encrypted. `gateway -store-ca` and `gateway -bank-ca` do that, and the security drills use them.
- One sale ID can't charge two cards, as long as the payment company or the switch remembers it. If both restart, only the bank that had the first sale does.
- The switch keeps its report in memory, and it only shows what the banks would owe each other. It doesn't settle anything. Its report page has no sign-in. On your computer only you can open it, and in EVE-NG only the desk's own network can.
- The way auth numbers, routes and settings are made here is simpler than in a real card network.
- Real payment companies keep PIN keys inside a sealed hardware box (an HSM), and real PIN pads and cards protect their own keys. Here they are ordinary files made by `labcert`.
- The practice till stands in for a real PIN pad. The PIN goes from the browser to the checkout unlocked, and in EVE-NG that is over the desk's own network. The till has no sign-in either.
- The card's signature and offline limits are simplified. A real card also checks that an approval came from its bank.
- `labcert` replaces every key. Sales saved before that can't be sent afterwards. They stay on the waiting list and count towards its limit.
- A real server has no shell and no packet recorder. The machines here have both, so that you can look around.
- Nobody has measured yet how much people learn from it.
- This is a learning project. It isn't certified against PCI DSS or any other payment standard.

## Progress

1. **Payment path:** done.
2. **Network:** done. It runs on EVE-NG with two Cisco routers, a firewall and two internet lines.
3. **PINs and offline sales:** done. PINs are checked by the bank or by the card, and small sales carry on while the internet is down.
4. **Break it and record it:** done. Each part was broken in turn, and the store and the bank agreed on the money every time. See the [results and recordings](network/README.md#test-results).
5. **Practice till and report:** done.
6. **Lessons, cases, packets, terminal settings and a switch:** done.
7. **Everything in EVE-NG, with six network cases:** done.
8. **The EVE-NG lab in your own browser, and a user manual:** done.
9. **The full network in Docker, with Linux routers:** done.

## Licence

Copyright 2026 Sharquille Andrew. You may use, change and share this project under the [Apache License 2.0](LICENSE). It comes with no guarantee. The Cisco router software isn't part of it.
