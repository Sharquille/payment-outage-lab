# Payment outage lab

> Last night someone changed the payment company's settings. Since then no card reaches the bank. The till only saves small sales, and its light is red.

That is how a case begins. You get a complaint, find out what broke, repair it, and explain it to the person who complained.

The lab is a small card payment network that you run yourself: a shop, two internet providers, two routers, a payment company, a switch and two banks. A wrong line in a router is also a red light on a till, a queue of customers, and money that somebody loses. So you learn networks, security and payments together.

You can start without knowing any of the three. Everything is made up: the cards are test cards, the money isn't real, and nothing connects to a live payment system.

[![A case begins: a complaint arrives, the till's light is red, one card pays offline, another can't pay, and the checkout's log says the bank can't be reached](docs/videos/case.gif)](docs/videos/case.mp4)

*The start of a case, sped up. The [full video](docs/videos/case.mp4) takes about a minute, and it doesn't give the answer away.*

Just looking? You can tap a test card and cut the line on [the lab's website](https://payments.lexlabs.org), without installing anything.

Want to run the lab itself? [Set it up](#set-it-up), then [do your first lesson](#do-your-first-lesson).

## What you'll do

You start with six short lessons that show how a card payment works. Nothing is broken in them. After that come 23 cases, where something has gone wrong:

| Cases about | How many | You practise |
|---|---|---|
| Networks and servers | 3 | Finding the part that is at fault, and proving that it is or isn't the network |
| Payments | 3 | Response codes, PIN keys, cancelled sales, losses from offline sales |
| Security | 4 | Exposed card data, fraud, encryption, certificates |
| Payment terminals | 3 | Refused connections, signatures, bad advice |
| The switch between the banks | 3 | Where a card's messages go, who said no, and who owes whom at the end of the day |
| Routers and internet lines | 6 | Firewall rules, a backup line, routes, a false route, packet size, guest Wi-Fi |
| A shift on the security desk | 1 | Sorting six alerts into real and harmless |

You look for evidence with tools that people use at work, such as Wireshark, `openssl` and `grep`. If you get stuck, every case has four or five hints. The answers are in the `drills` folder, so stay out of there until you're done.

You can download a record of the cases you solved. It shows how each one relates to [MITRE ATT&CK](https://attack.mitre.org), the [MITRE Fight Fraud Framework](https://ctid.mitre.org/fightfraud), the [PCI DSS](https://www.pcisecuritystandards.org/document_library/) 4.0.1 card security rules and the [NICE](https://niccs.cisa.gov/tools/nice-framework) job roles. Those links are this project's own reading. None of these organisations made or approved the lab. It isn't certified against any payment standard, and your record isn't a certificate.

## Set it up

Not sure which one to choose? Use Docker.

| Where you run it | What you get |
|---|---|
| **Docker**, with the steps below | All 6 lessons and 23 cases |
| [**The small lab**](docs/small-lab.md), with or without Docker | 6 lessons and 17 cases on one machine, without the routers |

**A small limitation of Docker:** its two routers run Linux, not Cisco's own software, and there is no map to click on. If you have EVE-NG Pro and your own Cisco image, [you can have both](docs/eve-ng.md). You don't need them to do the lab: every lesson, case and check is there in Docker too, and the page gives you the commands for the routers you have.

### With Docker

You need [Docker](https://docs.docker.com/get-started/get-docker/) 28 or later, [Wireshark](https://www.wireshark.org), 1 GB of free memory and 4 GB of free disk space.

Use a computer for practice, not a server that does real work, because some of the lab's machines get more rights than Docker normally gives. The lab was tested with Docker 29 on Linux. It should also work with Docker Desktop on a Mac, or on Windows inside WSL, but nobody has tried that yet.

1. Press the green **Code** button at the top of this page, then **Download ZIP**. Open the ZIP to get the lab's folder.
2. Open a terminal. Type `cd` and a space, drag the lab's folder into the terminal, and press Enter.
3. Start the lab. The first time takes a few minutes and needs the internet:

   ```sh
   scripts/docker.sh start
   ```

4. Open `http://127.0.0.1:8090` in your browser. The page should say "0 of 29 solved".
5. Open a second terminal window and type this. It takes you inside the lab, where you read logs and change settings:

   ```sh
   docker exec -it -u desk -w /lab/drill-lab payment-lab-desk sh -l
   ```

   Each line should now start with `desk:`.

If you use Git, `git clone https://github.com/Sharquille/payment-outage-lab.git` replaces step 1.

### If it doesn't start

Look up the message you see in [Help with the set-up](docs/help.md#if-it-doesnt-start).

## Do your first lesson

On the lab's page, press the green button, **Start here**. It takes you through one sale, one step at a time. Nothing is broken in it, so you can't do anything wrong.

[![Lesson 1: a sale at the till, the same sale in the till's report, in the logs and in the switch report, one step at a time](docs/videos/lesson.gif)](docs/videos/lesson.mp4)

*Lesson 1, sped up. The [full video](docs/videos/lesson.mp4) shows it at normal speed.*

If lesson 1 works, your set-up is finished. The [user manual](docs/user-manual.pdf) explains the rest, such as how to read logs and packets.

## When you're done for the day

In the first terminal window, type:

```sh
scripts/docker.sh stop
```

Your progress stays. Type `scripts/docker.sh start` to go on another day. To remove the lab and get your disk space back, see [Remove the lab](docs/help.md#remove-the-lab).

## Read more

| Page | What it is for |
|---|---|
| [User manual](docs/user-manual.pdf) | Using the lab, and how a card payment works |
| [Help with the set-up](docs/help.md) | Error messages, the size of computer you need, and removing the lab |
| [The network lab](network/README.md) | The addresses, firewall rules, routers and test results |
| [How it is built](docs/how-it-is-built.md) | The code, its limits, and running one part on its own |
| [Report a security problem](SECURITY.md) | How to report one privately, if it isn't part of a case |

## Credits

Built by Sharquille Andrew, with these AI models:

- Claude Opus 5.6 (Anthropic)
- GPT-6.2 Sol, GPT-6.3 Astra and GPT-5.6 Luna (OpenAI)
- Kimi K3 (Moonshot AI) and DeepSeek V4.1 Flash (DeepSeek), through OpenCode

## Licence

Copyright 2026 Sharquille Andrew. You may use, change and share this project under the [Apache License 2.0](LICENSE). It comes with no guarantee. The Cisco router software isn't part of it. The typefaces, Newsreader and Karla, have [a licence of their own](look/files/OFL.txt).
