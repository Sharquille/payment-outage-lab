# Payment outage lab

A card is declined. The shop asks why, and you are the one they call.

This is a practice system that you run on your own computer. It holds a shop's card terminal and the companies behind it. The lab breaks something, somebody complains, and you find the reason and repair it. All of the cards and the money are made up.

[![One case in 45 seconds: a shop calls, a card is turned away, you look for the place where the payment stops, you repair it, and the lab checks your work](docs/videos/case.gif)](docs/videos/case.mp4)

*One case, from the phone call to the repair. It doesn't show what the cause was. [Watch it as a video](docs/videos/case.mp4).*

Not ready to install anything? On [the lab's website](https://payments.lexlabs.org) you can see what happens when a card is declined.

## What happens when somebody pays

```mermaid
flowchart LR
  terminal["Card terminal<br>in the shop"] --> company["Payment processor<br>works for the shop"] --> network["Card network<br>finds the bank"] --> bank["Issuing bank<br>gave out the card,<br>says yes or no"]
```

The answer comes back the same way, with a two-digit code. `00` is yes, `51` is insufficient funds, `91` is a bank that can't be reached. The shop only sees "Declined". In this lab you see all of it.

The computer of the card network that passes the messages on is called a **switch**. That is the name you will see in the lab.

## What you do

1. **Read the complaint.** A cashier, a manager or a customer tells you what they see. They may be wrong about the reason.
2. **Decide how urgent it is.** Is somebody losing money right now?
3. **Find the reason.** Make a sale yourself and follow it. The page gives you one task at a time, and next to it only the tools that the task needs.
4. **Repair it.** The lab makes its own sales, and tells you if everything works and is still safe.

You don't need to know anything about payments, networks or security. Eight short lessons come first, and nothing is broken in them. Every case has hints.

## The 30 cases

| The question | What you practise | Cases |
|---|---|---|
| "What do I tell this customer?" | What the decline codes mean, and what a shop should do next | 3 |
| "It's my card. Why won't it work?" | Checking that it is the customer: a tap, a PIN, and a yes in the bank's app | 2 |
| "Everyone says it isn't them. Who is right?" | Testing each part, and proving where it stops | 3 |
| "It says cancelled. Where is my money?" | Following one payment through every record | 3 |
| "How do the card numbers get out?" | Finding leaks and thieves, and shutting them out | 5 |
| "The line is fine. Why does nothing go through?" | Signing on at a bank, and keeping a quiet line open | 2 |
| "It was approved. Why weren't we paid?" | Payments with one message and with two: authorization, hold and capture | 2 |
| "Why can only one bank's customers not pay?" | How a card finds its bank, and how banks settle up | 3 |
| "The internet works. Why can't we sell?" | Routers, firewalls and a backup line | 6 |
| "Six alerts came in tonight. Which are real?" | A security analyst's morning | 1 |

The answers are in the `drills` folder, so stay out of there until you're done.

## Set it up

You need [Docker](https://docs.docker.com/get-started/get-docker/) 28 or later, 1 GB of free memory and 4 GB of free disk space.

Use a computer for practice, not a server that does real work, because some of the lab's machines get more rights than Docker normally gives. The lab was tested with Docker 29 on Linux. It should also work with Docker Desktop on a Mac, or on Windows inside WSL, but nobody has tried that yet.

1. Press the green **Code** button at the top of this page, then **Download ZIP**. Open the ZIP to get the lab's folder.
2. Open a terminal. Type `cd` and a space, drag the lab's folder into the terminal, and press Enter.
3. Start the lab. The first time takes a few minutes and needs the internet:

   ```sh
   scripts/docker.sh start
   ```

4. Open `http://127.0.0.1:8090` in your browser. The page should say "0 of 38 solved": 8 lessons and 30 cases.
5. Only for the six network cases: install [Wireshark](https://www.wireshark.org), open a second terminal window, and type this. It takes you inside the lab, where you reach the routers:

   ```sh
   docker exec -it -u desk -w /lab/drill-lab payment-lab-desk sh -l
   ```

   Each line should now start with `desk:`.

If you use Git, `git clone https://github.com/Sharquille/payment-outage-lab.git` replaces step 1.

### If it doesn't start

Look up the message you see in [Help with the set-up](docs/help.md#if-it-doesnt-start).

### Other ways to run it

| | What you get |
|---|---|
| [The small lab](docs/small-lab.md) | 8 lessons and 24 cases on one machine, with or without Docker. It leaves out the six cases about routers |
| [EVE-NG Pro](docs/eve-ng.md) | An extra for people who already have it: a map to click on, and Cisco's own software on the two routers. Docker has the same lessons and cases, with Linux routers |

## Do your first lesson

On the lab's page, press the green button, **Start here**. It takes you through one sale, one step at a time. Nothing is broken in it, so you can't do anything wrong.

If lesson 1 works, your set-up is finished. The [user manual](docs/user-manual.pdf) explains the rest, such as what each tool is for.

## When you're done for the day

In the first terminal window, type:

```sh
scripts/docker.sh stop
```

Your progress stays. Type `scripts/docker.sh start` to go on another day. To remove the lab and get your disk space back, see [Remove the lab](docs/help.md#remove-the-lab).

## Read more

| Page | What it is for |
|---|---|
| [User manual](docs/user-manual.pdf) | Using the lab, how a card payment works, and what every code means |
| [Help with the set-up](docs/help.md) | Error messages, the size of computer you need, and removing the lab |
| [The network lab](network/README.md) | The addresses, firewall rules, routers and test results |
| [How it is built](docs/how-it-is-built.md) | The code, its limits, and running one part on its own |
| [Report a security problem](SECURITY.md) | How to report one privately, if it isn't part of a case |

## What it isn't

It is a learning project. It never connects to a live payment system, and it isn't certified against any payment standard.

You can download a record of the cases you solved. It shows how each one relates to [MITRE ATT&CK](https://attack.mitre.org), the [MITRE Fight Fraud Framework](https://ctid.mitre.org/fightfraud), the [PCI DSS](https://www.pcisecuritystandards.org/document_library/) 4.0.1 card security rules and the [NICE](https://niccs.cisa.gov/tools/nice-framework) job roles. Those links are this project's own reading. None of these organisations made or approved the lab, and your record isn't a certificate.

## Credits

Built by Sharquille Andrew, with these AI models:

- Claude Opus 5.6 (Anthropic)
- GPT-6.2 Sol, GPT-6.3 Astra and GPT-5.6 Luna (OpenAI)
- Kimi K3 (Moonshot AI) and DeepSeek V4.1 Flash (DeepSeek), through OpenCode

## Licence

Copyright 2026 Sharquille Andrew. You may use, change and share this project under the [Apache License 2.0](LICENSE). It comes with no guarantee. The Cisco router software isn't part of it. The typefaces, Newsreader and Karla, have [a licence of their own](look/files/OFL.txt).
