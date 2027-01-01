# The network lab

Twelve machines: a shop, two internet providers, a payment processor behind a firewall, a switch, two banks, and your desk. They run in Docker. If you have EVE-NG Pro, you can also have [Cisco's own routers and a live map](#docker-or-eve-ng).

```mermaid
flowchart LR
  subgraph shop["The shop"]
    checkout["checkout<br/>10.50.10.10"]
    guest["guest-wifi<br/>10.50.30.10"]
    store["store-edge<br/>router"]
  end
  subgraph net["The internet"]
    a["provider-a<br/>main line"]
    b["provider-b<br/>backup line"]
  end
  subgraph company["The payment processor"]
    pay["pay-edge<br/>router and firewall"]
    gateway["payment-processor<br/>10.70.1.10"]
    settings["settings-server<br/>10.70.1.20"]
  end
  subgraph banks["The banks and the switch"]
    bank["bank<br/>10.70.2.10"]
    switch["switch<br/>10.70.2.20"]
    harbour["harbour-bank<br/>10.70.2.30"]
  end
  checkout --- store
  guest --- store
  store --- a --- pay
  store --- b --- pay
  pay --- gateway
  pay --- settings
  pay --- bank
  pay --- switch
  pay --- harbour
```

`desk` isn't in the picture. It has a network of its own to every machine, 10.99.0.0/24, the way a support team does. Breaking the shop's network can't lock you out. The guest's laptop is set up to reach only the desk on it, so it isn't a way around the shop's router.

## Set it up

The [project page](../README.md#set-it-up) has the steps for Docker, and [another page](../docs/eve-ng.md) has those for EVE-NG. This page explains the network itself, and how the two differ.

## Docker or EVE-NG

Docker runs the same machines, cables and addresses, and all 32 lessons and cases. The routers and the map are the difference:

| | EVE-NG | Docker |
|---|---|---|
| The routers | Cisco CSR1000v, from your own image | Linux |
| Routes | Cisco's commands | [FRR](https://frrouting.org), which takes nearly the same commands: `ssh store-edge` |
| Firewall rules | Access lists and a zone firewall | nftables, the firewall inside Linux: `ssh root@store-edge` |
| The map | Live: click a machine to type on it, or watch one cable | The drawing on this page. `ssh` takes you to each machine, and the page has the recordings |
| Ready after | About two minutes | About ten seconds |
| Your screen | The desk's own, with Wireshark on it | Your own browser, and Wireshark on your own computer. Download the packets from the page, then type `scripts/wireshark.sh` |

The page shows the right commands and hints for the routers you have. Cisco is what many job adverts ask for. FRR and nftables are what many cloud and data centre networks run, so neither is second best. Without EVE-NG you miss Cisco's own commands and the live map, but no lesson and no case.

Docker's networks play the part of the switches and cables. Only the desk can be reached from outside them, and only from your own computer, on ports 8090, 8080 and 8092. The desk is also the only machine with a way out to the internet, and the lab doesn't use it. The routers and providers get more rights than a normal container (`SYS_ADMIN`), because FRR doesn't start without them. The other machines can only change their own network (`NET_ADMIN`). Run it on a computer you use for practice, not on a server that does real work.

This has been tested with Docker 29 on Linux. It should also work with Docker Desktop on a Mac, or on Windows inside WSL, but nobody has tried that yet. The case "Back, but slow" needs a part of Linux called `sch_netem`, which some of those systems leave out.

`scripts/docker.sh stop` stops the lab and keeps your record. `scripts/docker.sh remove` deletes the machines, and your record with them. The images stay until you [clean up](../docs/help.md#remove-the-lab).

## Work at the desk

In EVE-NG, the bar at the bottom of the desk's screen opens the page, Wireshark, a terminal and a text editor. In Docker, the page shows the command that opens a terminal. The terminal starts in the lab's folder:

| Folder | What it holds |
|---|---|
| `settings` | One settings file for each part. A change counts once you restart that part on the page |
| `logs` | What each part writes down, live |
| `certs` | The certificates and keys |
| `packets` | What each machine recorded since the case began |

Every line in the terminal starts with the name of the machine you are on, such as `desk:`. `ssh checkout` takes you to that machine and `ssh store-edge` to that router. Every name on the map works. You can also click a machine on the map and type there.

To see one cable live in EVE-NG, right-click its label on the map, such as `eth0` next to `bank`, choose Capture and then the machine, and pick Ethernet. Before EVE-NG 7.4, Capture is in the machine's own menu. EVE-NG's Wireshark can't read the card messages. The page's own recordings cover the payment machines that the case uses and both providers, all at the same moment, so you can compare what left the shop with what arrived.

Every new case puts back what the last one changed on the routers and the providers. If you have locked the desk out of a router, stop that machine in EVE-NG and start it again, or run `scripts/docker.sh stop` and `start`.

## Work from your computer

You can leave the machines in EVE-NG and use the lab in your own browser. From the project folder on your computer:

```sh
scripts/eve.sh <server>
```

`<server>` is the name you use to reach the EVE-NG server with `ssh`, without typing a password. If you leave it out, it is `eve-ng`. Here is how to [give your server a name](../docs/eve-ng.md#give-your-server-a-name).

The page, the card terminal and the switch report open at `127.0.0.1`, and only for your computer. To change settings and reach the routers, press Terminal on the page. The window opens on your Mac, and what you type goes to `desk`. On Linux, the page shows the command for it.

Everything travels inside your `ssh` connection, so it works wherever that does, such as over a VPN. The Wireshark buttons on the page open the recording in Wireshark on your computer, if it is installed, and keep a copy in `captures`. Press Ctrl-C to stop. The lab in EVE-NG keeps running.

## What may connect

| From | To | Port |
|---|---|---|
| Checkout | Payment processor | 8443 |
| Checkout | Settings server | 8445 |
| Payment processor | Banks and switch | 5001 to 5010 |

Other shops reach the payment processor over the internet too, so its firewall lets anyone try port 8443. The payment processor can ask every checkout for a certificate, but that is off until you switch it on in a security case. The routers also exchange routes with the providers. Everything else is dropped, except that guests may ping the store router. That ping shows a guest is connected, so a failed attack means it was blocked.

Both routers prefer provider A. BGP chooses the line, and BFD checks twice a second that the other end is alive.

## Record packets from your computer

From the project folder on your computer:

```sh
scripts/packets.sh <server> bank
```

`<server>` is the name you use to reach the EVE-NG server with `ssh`, without typing a password. Press Ctrl-C to stop. The recording is saved in `captures` on your computer and opens in Wireshark. Nothing stays on the server except a 10 MB recorder image, which is built the first time.

Any machine that isn't a Cisco router will do. To see what a router sends, record the machine at the other end. The internet providers have two connections, so add `eth1` for the second one.

## Test the lab itself

The tests that solve every case on one computer can also solve them on the machines, with the real routers. Stop any case on the page first. On your computer, build the tests:

```sh
GOOS=linux GOARCH=amd64 go test -c -o drills.test ./drills
```

Copy `drills.test` to `/lab/test` on `desk`. Then, on `desk`, from that folder:

```sh
LAB_DESK=1 ./drills.test -test.parallel 1 -test.v
```

In the Docker lab, the desk is `payment-lab-desk`, and it is `LAB_DESK=docker`.

## Test results

These are this project's own results, written down after each run.

### Version 0.6

Run on 26 December 2026 (UTC) with EVE-NG Pro 7.2.0-18, two CSR1000v routers and version 0.6.0. A program worked at `desk`, the way a learner does. It started each case, answered its questions, made the repair from the last hint, and pressed Check.

| What was tried | Result |
|---|---|
| The 6 lessons and 16 cases that also run on one computer | 22 of 22 solved |
| The 6 network cases on the Cisco routers | 6 of 6 solved |
| Checking a case before its repair, or without its answers | Refused, as it should be |
| All 28, one after another | 8 minutes 20 seconds |

Version 0.6.1 has the hints and start-up fixes that those tests led to. Started from nothing, it was ready in about two minutes. One lesson, one switch case and one network case were solved on it. The small lab has only been tested in Docker, not in EVE-NG.

Version 0.6.2 changes only the map: one set of icons, even spacing, and the desk's own cables hidden. All 28 were solved on it again. `scripts/eve.sh` was then used from another computer over a VPN, to start four of them, solve a lesson and download the packets. It also ran the small lab, in Docker.

Version 0.6.3 closes the gaps that a review of the whole project found. The main ones:

- A guest on the shop's Wi-Fi could reach `checkout` over the desk's own cables. Now only the desk can use them. The fix was tried on the running lab: the guest's request timed out, and the desk could still reach the guest.
- One sale ID could be used again for another card or amount. The checkout, the payment processor and the switch now refuse that.
- Another website, open in the same browser, could have used the card terminal. The card terminal and the switch report now refuse such requests.

The new drills program solved all 28 again on the real routers, while the other machines still ran 0.6.2. The finished 0.6.3 desk solved the 22 of the small lab in Docker. The full 0.6.3 lab has not been started in EVE-NG yet.

Two things the routers taught us:

- A new route preference doesn't count at once. The router acts on it after about 33 seconds, and `clear ip bgp * soft in` doesn't speed it up.
- `clear ip bgp *` is no shortcut either. It also makes the router forget the shop's own network, for up to a minute.

The Docker lab came last. All 28 were solved on it with Docker 29.5.2 on Linux, with FRR 10.7.1 and nftables 1.1 on the two routers. It starts in about 4 seconds and uses 160 MB of memory before the first case. Stopping and starting it kept the record, and a start that was interrupted on purpose repaired itself the next time.

Building it, and a last review of everything, found faults that the EVE-NG lab had too:

- In the first case, the last hint corrected the port, but on separate machines the address was wrong as well. Now only the port is.
- In "The spare line", provider B threw the shop's packets away, although the right answer says that they reach the payment processor.
- "It connects, then nothing" couldn't be played twice within ten minutes after one of its two repairs.
- Two cases accepted a repair that opened too many ports, or left half of the fault behind.
- A restarted payment processor told the bank to reverse $0.00. The bank gave back the right amount, but the messages didn't add up.
- Two cards with the same last four digits counted as one card, if they also had the same sale ID.
- Wireshark showed only the first of two card messages in one packet.

Version 0.6.4 closes what that review left open:

- "After the tidy-up" now reads the firewall's rules too. Before, it tried only a few doors, and missed an extra one such as port 9443.
- The Linux `pay-edge` threw away its own "this packet is too big" messages, so a sender behind a narrower line waited for ever. With the payment processor's cable set to 1400 bytes, 0 of 6000 bytes arrived before, and all 6000 now. The Cisco router still keeps these messages to itself (`no ip unreachables`). Every cable behind it carries 1500, so nothing is lost there unless you change one. Tried on the Cisco `pay-edge` with that cable at 1400 bytes: 0 of 6000 bytes arrived, and all 6000 once it was allowed to send them.
- In the case file, an update or a change record from a second try now stands under its own complaint, with the right amounts.
- The payment processor writes down which sale IDs were used, with a keyed fingerprint of the card and no card number. One ID can't charge two banks any more, even if the payment processor and the switch both restart.
- An offline sale that the payment processor can't open no longer uses up the store's offline limit.
- The page shows a bar for what you have solved. While you wait, another one counts the machines that are ready, or the steps of setting up a case.

All 28 were solved again with 0.6.4, on the Docker lab and on the EVE-NG lab with its Cisco routers. So were the 22 of the small lab.

On 27 December 2026 the server was updated to EVE-NG Pro 7.4.0-2. All 28 were solved on it once more, with the same lab and the same routers. That day showed one fault: after the machines were stopped from the map, the desk's browser came back with "Sorry. We're having trouble getting your pages back" instead of the lab's page. It now opens the lab's page.

The same day, the whole lab was checked for waste, stuck programs and open doors. Nothing was removed. What changed:

| What was wrong | Before | Now |
|---|---|---|
| One machine freezes while a case starts | The page was still stuck after 400 seconds, and refused everything | It gives up after 40 seconds, and works again as soon as the machine is back |
| A guest on the Wi-Fi tries the desk's screen in EVE-NG, which has no password | It opened | Refused. Only EVE-NG's own console can open it |
| A guest tries the lab's page in Docker | It opened | Refused |
| The drills are killed or crash | Programs could stay behind | None is left after a quarter of a second |
| A stop while the bank is frozen, on a Mac | 2.7 seconds | A quarter of a second |
| A sale after 120,000 others, with "One dollar at a time" left open | Wrote 13.7 MB to the disk | Writes one line |
| Ended programs that stay in the list, in Docker | 3 | 0 |
| A page in a hidden tab | Asked for news 40 times a minute | Asks nothing until you come back |
| Rights in Docker | Four short helpers with every right there is | None |
| A case that is left open and forgotten | Kept working and writing for as long as the machine was on | Stops by itself after 8 hours. In the test, 17 programs on ten machines went down to one, the page |
| Logs, the checkout's keys, and the lists of sales | Grew without an end | Each has a [limit](../docs/how-it-is-built.md#what-it-writes-and-where-that-stops) |
| A recording | Ended after 500,000 packets, however large they were | All recorders of a case together also end at 200 MB |
| Quitting the lab | Left the last logs and recording on the disk | Deletes them. Your record and saved recordings stay |
| A machine in Docker that runs wild | Could use every CPU core | One at most |

Afterwards, all 28 were solved again on the EVE-NG lab with its Cisco routers, and on the Docker lab. The 22 of the small lab were solved in Docker and on a Mac. Starting a lesson, pressing Check and opening the page take as long as before, or a little less.

Then the page and the terminals were made easier to follow. A lesson or case is now one list of steps, with one step open at a time and the tools always beside it. Every terminal says which machine it is on, and on the desk it opens next to the steps instead of on top of them. All 28 were solved again on the EVE-NG lab and on the Docker lab, and the 22 of the small lab on a Mac.

Version 0.6.5 adds one case, "Only online customers", with a web shop's payment page. A repair has to do two things: end the fault, and keep it from coming back. Half a repair is refused, and so is a rule that lets everything through. All 29 were solved on the EVE-NG lab with its Cisco routers and on the Docker lab, and the 23 of the small lab in Docker, on one processor and 256 MB. In EVE-NG, the new case was also worked by hand on the desk, from the complaint to the last page.

Version 0.7.0 adds three cases about declined cards and six more response codes. Each case now opens with a scene, and shows only the tools that it needs. All 32 were solved on the Docker lab with its Linux routers, and the 26 of the small lab on a Mac. Afterwards, all 32 were also solved on the EVE-NG lab with its Cisco routers.

Version 0.7.1 puts the tools on the page itself. It adds two lessons and six cases, about talking to the bank and about checking the customer, and drops two older cases. All 38 were solved on the Docker lab with its Linux routers. The 32 of the small lab were solved in Docker with nothing but the page. Afterwards, all 38 were also solved on the EVE-NG lab with its Cisco routers.

Version 0.7.2 is the same lab with one repair on the page: a right answer now stays as it is. Before, you could still change it, and the last check could then count it as wrong. The 32 of the small lab were solved again in Docker.

One limit stays in "The spare line". A Cisco router can take up to a minute to announce a network that you add. If you announce too much and press Check before that, the lab may still accept it.

### Versions 0.4.0 and 0.5.0

These versions had nine machines and other names: `pos-1` is now `checkout`, `gateway-1` is `payment-processor`, `bank-1` is `bank`, `isp-a` and `isp-b` are `provider-a` and `provider-b`, and `guest-1` is `guest-wifi`.

Run on 26 December 2026 (UTC) with EVE-NG Pro 7.2.0-18 and version 0.4.0, before the practice card terminal was added. A second checkout made about three $1.00 sales a second, half of them with the card whose PIN only the bank can check. After every test, the sales the store counted as paid were compared with the sales the bank charged for. They matched every time.

| What broke | What customers saw | What happened to the money |
|---|---|---|
| Main line, 12 seconds | The routers moved to the backup line in 1.3 seconds. The slowest sale took 1.7 seconds and none failed | 89 paid, 89 charged |
| Both lines, 31 seconds | The sale in progress failed after 13 seconds. After that, small sales were saved in 3 seconds each | 36 paid, 36 charged |
| `store-edge` restarted | Nothing reached the bank for 2 minutes. 5 sales saved, the rest refused | 63 paid, 63 charged |
| `pay-edge` restarted | The same | 45 paid, 45 charged |
| Payment processor unplugged, 12 seconds | The sale in progress failed after 12 seconds | 61 paid, 61 charged |
| Payment processor hung, 30 seconds | The sale in progress failed after 13 seconds. After that, small sales were saved in 3 seconds each | 36 paid, 36 charged |
| Bank unplugged, 12 seconds | The sale in progress failed after 6 seconds. After that, small sales were saved at once | 63 paid, 63 charged |
| Bank hung, 12 seconds | The same | 63 paid, 63 charged |
| Checkout killed in the middle of a sale | It reversed that sale when it restarted | 42 paid, 42 charged |

Every sale that failed in progress was reversed, and every offline sale was sent once the fault was over. The card, not the checkout, stopped the saving at 5 sales in a row.

These tests found one fault. When the payment processor hung, every customer waited 10 seconds before the checkout gave up. It now gives up after 3. The hung payment processor test was repeated with the fix. The router tests also ran with it, and the others ran before it.

| Other checks | Result |
|---|---|
| Start all eight machines from nothing | First sale approved after 1 minute 53 seconds |
| Guest tries the payment processor and the checkout | Blocked by `store-edge` and logged |
| Checkout tries the bank directly | Blocked |
| Memory on the 64 MB machines | 9 MB or less each |

### With the practice card terminal

Run the same day with version 0.5.0. Sales came from `browser-1`, about two a second while the lines were cut one at a time.

| What was tried | Result |
|---|---|
| Main line cut | 12 sales, none failed. The slowest took 1.7 seconds |
| Both lines cut | The sale in progress was reversed after 13 seconds. Two small sales were saved. A bank PIN sale and one of $50.01 were refused |
| Both lines mended | The light turned green and the offline sales were sent within 4 seconds. One was paid. The other, from the empty card, was lost by the store |
| Time for the light to turn red | About 4 seconds |
| Store's records against the bank's | 35 paid, 35 charged, matched sale by sale |
| Guest tries the card terminal | Blocked by `store-edge` |
| Memory | 5 MB for the checkout |

## Recordings

`recordings` holds 47 seconds of network traffic and the three logs from the same time. The main line was cut at 05:11:03, and the bank was frozen from 05:11:17 to 05:11:29.

| File | What it shows |
|---|---|
| `backup-line.pcap` | Provider B's line. It carries no sales until the main line is cut, and then only encrypted ones |
| `bank-line.pcap` | The messages between the payment processor and the bank |
| `bank-line.txt` | The same messages in plain words |
| `checkout.log`, `payment-processor.log`, `bank.log` | What each part wrote down |

Follow the sale that was caught by the frozen bank:

```sh
scripts/trace.sh BV5D7PAVCZLT network/recordings/*.log
```

| Time | What happened |
|---|---|
| 05:11:18.07 | The checkout starts the sale and the payment processor sends it to the bank |
| 05:11:20.07 | No answer. The checkout tells the customer it failed and saves a reversal |
| 05:11:28.92 | The bank wakes up and takes the money, too late to tell anyone |
| 05:11:30.10 | The reversal arrives and the bank gives the money back |

The recordings contain only published test card numbers.
