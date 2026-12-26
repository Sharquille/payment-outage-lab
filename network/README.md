# The network lab

Eight machines in EVE-NG Pro: a store, two internet providers, and the payment side behind a firewall.

```mermaid
flowchart LR
  pos["pos-1<br/>checkout"] --- store["store-edge<br/>Cisco router"]
  guest["guest-1<br/>guest Wi-Fi"] --- store
  store --- a["isp-a<br/>main line"]
  store --- b["isp-b<br/>backup line"]
  a --- pay["pay-edge<br/>Cisco router and firewall"]
  b --- pay
  pay --- gateway["gateway-1<br/>payment company"]
  pay --- bank["bank-1<br/>bank"]
```

The checkout makes a $1.00 sale every 5 seconds. The guest machine tries to break in every 10 seconds.

## Set it up

You need EVE-NG Pro, about 9 GB of free memory on it, and your own Cisco image named `csr1000vng-universalk9.17.03.05-serial`. This repo doesn't include Cisco software. The CSR1000v is past Cisco's end of support, so keep it inside the lab.

1. On the EVE-NG server, from a copy of this repo, build the images:

   ```sh
   for app in bank gateway pos isp guest; do
     docker -H tcp://127.0.0.1:4243 build --target "$app" -t "payment-lab-$app:0.4.0" .
   done
   ```

2. On your computer, from the project folder, make the lab files:

   ```sh
   go run ./cmd/labcert && go run ./cmd/labfile
   ```

3. In EVE-NG's file manager, import `eve/payment-lab-0-4-0.zip`, open the lab and start all nodes. The routers need about two minutes to boot. Until then the checkout saves up to 5 sales, then reports `offline`.

`eve/payment-lab-small-0-4-0.zip` holds only the checkout, payment company and bank on one shared network. Use it to check the programs without the routers.

The lab files contain every key in the lab, so git ignores them. Don't share them.

## Addresses

| Machine | Address |
|---|---|
| pos-1 | 10.50.10.10 |
| guest-1 | 10.50.30.10 |
| gateway-1 | 10.70.1.10 |
| bank-1 | 10.70.2.10 |
| Provider A links | 203.0.113.0/29 |
| Provider B links | 198.51.100.0/29 |

## What may connect

| From | To | Port |
|---|---|---|
| Checkout | Payment company | 8443 |
| Payment company | Bank | 5001 |

The routers also exchange routes with the providers. Everything else is dropped, except that guests may ping the store router. That ping shows a guest is connected, so a failed attack means it was blocked.

Both routers prefer provider A. BGP chooses the line, and BFD checks twice a second that the other end is alive.

## Break it

To cut a line, right-click `isp-a` or `isp-b` in EVE-NG and choose Stop. The bank and payment company keep their records in memory, so stopping either one clears its records.

## Test results

Run on 26 December 2026 (UTC) with EVE-NG Pro 7.2.0-18 and version 0.4.0. A second checkout made about three $1.00 sales a second, half of them with the card whose PIN only the bank can check. After every test, the sales the store counted as paid were compared with the sales the bank charged for. They matched every time.

| What broke | What customers saw | What happened to the money |
|---|---|---|
| Main line, 12 seconds | The routers moved to the backup line in 1.3 seconds. The slowest sale took 1.7 seconds and none failed | 89 paid, 89 charged |
| Both lines, 31 seconds | The sale in progress failed after 13 seconds. After that, small sales were saved in 3 seconds each | 36 paid, 36 charged |
| `store-edge` restarted | Nothing reached the bank for 2 minutes. 5 sales saved, the rest refused | 63 paid, 63 charged |
| `pay-edge` restarted | The same | 45 paid, 45 charged |
| Payment company unplugged, 12 seconds | The sale in progress failed after 12 seconds | 61 paid, 61 charged |
| Payment company hung, 30 seconds | The sale in progress failed after 13 seconds. After that, small sales were saved in 3 seconds each | 36 paid, 36 charged |
| Bank unplugged, 12 seconds | The sale in progress failed after 6 seconds. After that, small sales were saved at once | 63 paid, 63 charged |
| Bank hung, 12 seconds | The same | 63 paid, 63 charged |
| Checkout killed in the middle of a sale | It cancelled that sale when it restarted | 42 paid, 42 charged |

Every sale that failed in progress was cancelled, and every saved sale was sent once the fault was over. The card, not the checkout, stopped the saving at 5 sales in a row.

These tests found one fault. When the payment company hung, every customer waited 10 seconds before the checkout gave up. It now gives up after 3. The hung payment company test was repeated with the fix. The router tests also ran with it, and the others ran before it.

| Other checks | Result |
|---|---|
| Start all eight machines from nothing | First sale approved after 1 minute 53 seconds |
| Guest tries the payment company and the checkout | Blocked by `store-edge` and logged |
| Checkout tries the bank directly | Blocked |
| Memory on the 64 MB machines | 9 MB or less each |

## Recordings

`recordings` holds one minute of network traffic and the three logs from the same minute. The main line was cut at 05:11:03, and the bank was frozen from 05:11:17 to 05:11:29.

| File | What it shows |
|---|---|
| `backup-line.pcap` | Provider B's line. It carries no sales until the main line is cut, and then only encrypted ones |
| `bank-line.pcap` | The messages between the payment company and the bank |
| `bank-line.txt` | The same messages in plain words |
| `checkout.log`, `payment-company.log`, `bank.log` | What each part wrote down |

Follow the sale that was caught by the frozen bank:

```sh
scripts/trace.sh BV5D7PAVCZLT network/recordings/*.log
```

| Time | What happened |
|---|---|
| 05:11:18.07 | The checkout starts the sale and the payment company sends it to the bank |
| 05:11:20.07 | No answer. The checkout tells the customer it failed and saves a cancel |
| 05:11:28.92 | The bank wakes up and takes the money, too late to tell anyone |
| 05:11:30.10 | The cancel arrives and the bank gives the money back |

The recordings contain only published test card numbers.
