# Payment outage lab

A pretend store, payment company and bank, built to show one thing: when the network breaks in the middle of a sale, the customer is never charged twice.

Everything here is made up. The card numbers are published test numbers, the money isn't real, and nothing connects to a live payment system.

## Try it

You need [Go](https://go.dev/dl/) 1.27.5 or later.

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

## How it works

```mermaid
flowchart LR
  pos["Checkout"] -->|"HTTPS, port 8443"| gateway["Payment company"]
  gateway -->|"ISO 8583, port 5001"| bank["Bank"]
```

ISO 8583 is the message format card systems use.

- **No answer doesn't mean "no".** The bank may already have taken the money. The checkout saves a cancel, and keeps sending it until the bank confirms.
- **A crash is treated the same way.** Every sale is on the disk before it is sent. After a restart, a sale with no answer is cancelled.
- **Repeats are safe.** Every sale has its own ID. The payment company and the bank both recognise it, so sending a sale twice charges once.
- **A cancel can overtake its sale.** The bank remembers the cancel and refuses the sale if it turns up later.
- **The payment company and bank share one open line.** When it is quiet, the payment company asks "are you there?". No answer means the line is dead, so the next sale is told at once instead of waiting.
- **One ID follows the sale everywhere.** Print any sale's journey with `scripts/trace.sh <sale ID>`.

The line to the bank uses Moov's [iso8583](https://github.com/moov-io/iso8583) and [iso8583-connection](https://github.com/moov-io/iso8583-connection), open-source Go libraries for card messages. In version 0.9.4 of iso8583-connection, a line that fails at the same moment as a sale times out can hang and never be reported as closed. `gateway/bankline.go` avoids this with its own time limit and its own reconnecting, and `gateway/bankline_test.go` forces the two to meet 100 times.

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
| `pos cancel -id <sale ID>` | Cancels a sale |
| `pos send` | Sends saved sales and cancels now |
| `pos list` | Shows sales that aren't finished |

`pay` and `shop` also send anything waiting as soon as the bank answers a sale.

## What's in the repo

| Folder | What it holds |
|---|---|
| `pos` | The SDK a shop app calls to take a payment |
| `gateway` | The payment company |
| `bank` | The pretend bank |
| `cardmsg` | The ISO 8583 messages between the payment company and the bank |
| `chip` | The pretend chip card |
| `pinlock` | Locks PINs at the checkout, re-locks them at the payment company, opens them at the bank |
| `safefile` | Saves files so a crash can't leave half of one |
| `cmd` | The programs you run, plus `labcert` (makes the certificate, keys and test cards) and `labfile` (writes the EVE-NG labs) |
| `tests` | Sales run through all three parts over real connections |
| `network` | [The EVE-NG lab](network/README.md): router settings, addresses, test results and recordings |

Run the tests with `go test -race ./...`.

## Limits

- The bank and payment company keep their records in memory, so a restart clears them. If the bank restarts, balances go back to the start.
- The payment company doesn't check which store is calling, and its link to the bank isn't encrypted.
- Real payment companies keep PIN keys inside a sealed hardware box (an HSM), and real PIN pads and cards protect their own keys. Here they are ordinary files made by `labcert`.
- The card's signature and offline limits are simplified. A real card also checks that an approval came from its bank.
- `labcert` replaces every key. Sales saved before that can't be sent afterwards.
- This is a learning project. It isn't certified against PCI DSS or any other payment standard.

## Progress

1. **Payment path:** done.
2. **Network:** done. It runs on EVE-NG with two Cisco routers, a firewall and two internet lines.
3. **PINs and offline sales:** done. PINs are checked by the bank or by the card, and small sales carry on while the internet is down.
4. **Break it and record it:** done. Each part was broken in turn, and the store and the bank agreed on the money every time. See the [results and recordings](network/README.md#test-results).
