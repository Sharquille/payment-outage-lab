# Payment outage lab

A payment network that breaks on purpose, so you can learn to find out why. It is a shop, two internet providers, two routers, a payment company, a switch and two banks, each on its own machine. It runs in Docker with Linux routers, or in EVE-NG with real Cisco ones.

Most labs teach networks, or security, or payments. Here one fault crosses all three. A wrong line in a router is also a red light on a till, a queue of customers, and money that somebody loses. You get the complaint, find the cause, repair it, and explain it to the person who complained.

You don't need to know payments or security to start. Everything here is made up: the card numbers are published test numbers, the money isn't real, and nothing connects to a live payment system.

[![A case begins: a complaint arrives, the till's light is red, one card pays offline, another can't pay, and the checkout's log says the bank can't be reached](docs/videos/case.gif)](docs/videos/case.mp4)

A case begins. This preview is sped up. The [full video](docs/videos/case.mp4) takes about a minute, has captions instead of sound, and doesn't give the answer away.

**This page gets the lab running.** Choose a row in the table below and follow only that set-up. After that, the [user manual](docs/user-manual.pdf) shows you how to use the lab.

- [Choose where to run it](#choose-where-to-run-it)
- [Set it up](#set-it-up)
- [Do your first lesson](#do-your-first-lesson)
- [Stop it, start it again, or remove it](#stop-it-start-it-again-or-remove-it)
- [If it doesn't start](#if-it-doesnt-start)
- [What is in the lab](#what-is-in-the-lab)
- [Read more](#read-more)
- [Credits](#credits)

## Choose where to run it

| Set-up | What you get | What you need |
|---|---|---|
| [**Docker, full**](#docker-full) | Everything: 6 lessons and 23 cases, on 12 machines. You use it in your own browser | Docker 28 or later, and [Wireshark](https://www.wireshark.org) |
| [**Docker, small**](#docker-small) | 6 lessons and 17 cases, on one machine | Docker 28 or later, and Wireshark |
| [**EVE-NG, full**](#eve-ng-full) | Everything, on 12 machines with a map and real Cisco routers | EVE-NG Pro, your own Cisco image, and [Go](https://go.dev/dl/) on your computer |
| [**EVE-NG, small**](#eve-ng-small) | 6 lessons and 17 cases, on one machine | EVE-NG Pro, and Go on your computer |
| [**Your computer**](#your-computer) | 6 lessons and 17 cases, without Docker | A Mac or Linux, Go 1.27.5 or later, Wireshark, `tcpdump` and `jq`. A recent Mac already has the last two |

It is the same lab everywhere. The other six cases need the routers, so only the two full set-ups have them.

**Not sure?** If you have EVE-NG Pro and a Cisco image, choose EVE-NG, full. If you don't, choose Docker, full.

### How big a computer you need

| Set-up | Processors | Free memory | Memory it really uses | Free disk | Ready in |
|---|---|---|---|---|---|
| Docker, full | 2 | 1 GB | About 200 MB | 3 GB to build it, 1.4 GB afterwards | 5 seconds |
| Docker, small | 1 | 1 GB | About 20 MB | 3 GB to build it, 1.2 GB afterwards | 1 second |
| EVE-NG, full | 4 | 11 GB | About 9 GB, of which 8 GB is the two Cisco routers | 4 GB to build it, 2.5 GB afterwards | 2 minutes |
| EVE-NG, small | 2 | 2 GB | About 600 MB | 3 GB to build it, 1.2 GB afterwards | Under half a minute |
| Your computer | 1 | 1 GB | About 100 MB | 500 MB, besides Go and Wireshark | 1 second |

The spare memory is for the moment you check an alarm, when Wireshark reads the whole recording. With EVE-NG, these numbers are for the server. The processors for EVE-NG are advice, because it has only been tested on a server with 16. Wireshark and the browser on your own computer come on top.

Every machine in Docker and EVE-NG has a memory limit, so a mistake in one can't use up the whole computer. A case writes a few megabytes while you work on it, and never takes more than about 1 GB of disk, however long you leave it open. Keep that much free besides the numbers above. If nobody uses it for 8 hours, it stops by itself. [What it uses](docs/how-it-is-built.md#what-it-uses) has the numbers for each machine, and every limit.

## Set it up

Get the project first, in one of these two ways:

- **Download it.** Press the green Code button at the top of this page, then Download ZIP. Open the ZIP, and rename the folder that comes out of it from `payment-outage-lab-main` to `payment-outage-lab`. The steps below use that name.
- **Use Git.** Open a terminal and type:

  ```sh
  git clone https://github.com/Sharquille/payment-outage-lab.git
  ```

Every command below is for a terminal in the project's folder, unless it says otherwise. To get there, open a terminal, type `cd` and a space, drag the folder into the terminal, and press Enter.

### Docker, full

1. Install [Wireshark](https://www.wireshark.org) on your own computer. You read the network packets with it.
2. Start the lab. The first time, it builds the machines, which takes a few minutes and needs the internet:

   ```sh
   scripts/docker.sh start
   ```

3. Open `http://127.0.0.1:8090` in your browser.
4. Open a second terminal window for the desk, where you read logs and change settings:

   ```sh
   docker exec -it -u desk -w /lab/drill-lab payment-lab-desk sh -l
   ```

**It works when** the page says "0 of 29 solved" and each line in that terminal starts with `desk:`. Now [do your first lesson](#do-your-first-lesson).

Some of the machines get more rights than Docker normally gives. Run the lab on a computer for practice, not on a server that does real work. It has been tested with Docker 29 on Linux. It should also work with Docker Desktop on a Mac, or on Windows inside WSL, but nobody has tried that yet.

### Docker, small

1. Install [Wireshark](https://www.wireshark.org) on your own computer.
2. Build the lab. You do this once, and it needs the internet:

   ```sh
   docker build --target desk -t payment-lab-desk:0.6.6 .
   ```

3. Start it:

   ```sh
   docker run --rm --init --memory 1g --cpus 1 --log-opt max-size=1m --name payment-lab --hostname desk -p 127.0.0.1:8090:8090 -p 127.0.0.1:8080:8080 -p 127.0.0.1:8092:8092 payment-lab-desk:0.6.6
   ```

4. Open `http://127.0.0.1:8090` in your browser.
5. Open a second terminal window for a terminal inside the lab:

   ```sh
   docker exec -it -u desk -w /lab/drill-lab payment-lab sh -l
   ```

**It works when** the page says "0 of 23 solved" and each line in that terminal starts with `desk:`. Now [do your first lesson](#do-your-first-lesson).

### EVE-NG, full

If your computer can't reach the server with `ssh eve-ng` yet, [give your server a name](#give-your-eve-ng-server-a-name) first.

1. Put your own Cisco CSR1000v image, version 17.03.05, on the server at exactly this place. The project has no Cisco software in it:

   ```text
   /opt/unetlab/addons/qemu/csr1000vng-universalk9.17.03.05-serial/virtioa.qcow2
   ```

2. On the server, let EVE-NG use it:

   ```sh
   sudo /opt/unetlab/wrappers/unl_wrapper -a fixpermissions
   ```

3. On your computer, go to the folder above the project and copy the project to the server:

   ```sh
   scp -r payment-outage-lab eve-ng:
   ```

4. On the server, build the machines. This takes a few minutes and needs the internet:

   ```sh
   cd payment-outage-lab
   for app in bank gateway pos switch settings guest isp desk; do
     docker -H tcp://127.0.0.1:4243 build --target "$app" -t "payment-lab-$app:0.6.6" .
   done
   ```

5. On your computer, in the project's folder, make the lab file:

   ```sh
   go run ./cmd/labfile
   ```

6. In EVE-NG's file list, press Import and choose `eve/payment-lab-0-6-6.zip` from the project's folder.
7. Open the lab. In the menu on the left, choose More actions, then Start all nodes.
8. Click `desk` on the map. Its screen has the lab's page, Wireshark and a terminal, so there is nothing else to install.

**It works when** the page says "0 of 29 solved". It waits for the two routers first, which takes about two minutes. Now [do your first lesson](#do-your-first-lesson).

[![Steps 7 and 8: More actions, Start all nodes, a click on desk, and the lab's page when the routers are ready](docs/videos/setup.gif)](docs/videos/setup.mp4)

Steps 7 and 8, sped up. The [full video](docs/videos/setup.mp4) takes less than a minute, with the wait for the routers cut out.

Keep the zip file to yourself, because it holds the keys to the lab's machines. Each time you run `labfile`, it makes new keys. Cisco no longer updates this router software, so keep it inside the lab.

### EVE-NG, small

This is one machine, and it needs no Cisco image. If your computer can't reach the server with `ssh eve-ng` yet, [give your server a name](#give-your-eve-ng-server-a-name) first.

1. On your computer, go to the folder above the project and copy the project to the server:

   ```sh
   scp -r payment-outage-lab eve-ng:
   ```

2. On the server, build the machine. This takes a few minutes and needs the internet:

   ```sh
   cd payment-outage-lab
   docker -H tcp://127.0.0.1:4243 build --target desk -t payment-lab-desk:0.6.6 .
   ```

3. On your computer, in the project's folder, make the lab file:

   ```sh
   go run ./cmd/labfile
   ```

4. In EVE-NG's file list, press Import and choose `eve/payment-lab-small-0-6-6.zip` from the project's folder.
5. Open the lab, start `desk`, and click it.

**It works when** the page says "0 of 23 solved". Now [do your first lesson](#do-your-first-lesson).

### Your computer

1. Install [Go](https://go.dev/dl/) and [Wireshark](https://www.wireshark.org).
2. Allow the lab to record packets. You do this once:
   - On a Mac, run **Install ChmodBPF**, which comes in the Wireshark download.
   - On Linux, install `tcpdump`, `tshark` and `jq`, then type `sudo setcap cap_net_raw+ep "$(command -v tcpdump)"`. From then on, everyone who uses this computer can record its network traffic, also outside the lab. If you share the computer, choose Docker instead. You can [undo it](#undo-the-linux-permission) at any time.
3. Start the lab. The first start takes a minute:

   ```sh
   scripts/drills.sh
   ```

**It works when** your browser opens a page that says "0 of 23 solved". Now [do your first lesson](#do-your-first-lesson).

### EVE-NG in your own browser

You can leave the machines in EVE-NG and use the lab from your own computer. This is optional, and works with both EVE-NG set-ups:

```sh
scripts/eve.sh eve-ng
```

The page opens in your browser. Leave the terminal window open while you work, and press Ctrl-C when you're done. The lab in EVE-NG keeps running. Everything travels inside your `ssh` connection, so it also works over a VPN such as Tailscale, and nobody else on your network can open the pages. The page's Wireshark button uses the Wireshark on your computer, so install that too.

### Give your EVE-NG server a name

You do this once. Afterwards `ssh eve-ng` reaches the server without a password, and the lab's scripts can too. The next steps are for your own computer.

1. If you have no key yet, make one. Press Enter at each question:

   ```sh
   ssh-keygen
   ```

2. Open the file `~/.ssh/config` and add this, with your server's address and your user name in it:

   ```text
   Host eve-ng
     HostName 192.0.2.10
     User your-name
   ```

3. Copy your key to the server. It asks for your password one last time:

   ```sh
   ssh-copy-id eve-ng
   ```

4. Check it. This should print nothing and ask for nothing:

   ```sh
   ssh eve-ng true
   ```

## Do your first lesson

On the page, press the green button, **Start here**. It takes you through lesson 1, one step at a time. Nothing is broken in it, so you can't do anything wrong.

[![Lesson 1: a sale at the till, the same sale in the till's report, in the logs and in the switch report, one step at a time](docs/videos/lesson.gif)](docs/videos/lesson.mp4)

Lesson 1 from start to finish, sped up. The [full video](docs/videos/lesson.mp4) shows it at normal speed, with the waiting cut out. The [user manual](docs/user-manual.pdf) has the same lesson step by step, under "Your first lesson".

If lesson 1 works, your set-up is finished.

## Stop it, start it again, or remove it

| Set-up | Stop | Start again | Remove |
|---|---|---|---|
| Docker, full | `scripts/docker.sh stop` | `scripts/docker.sh start` | `scripts/docker.sh remove` |
| Docker, small | Ctrl-C in its terminal | Step 3 again | It removes itself when you stop it |
| EVE-NG | More actions, then Stop all nodes | More actions, then Start all nodes | Delete the lab in EVE-NG's file list |
| Your computer | Ctrl-C in its terminal | `scripts/drills.sh` | Clean up, then delete the project's folder |

Removing the lab also removes your record of what you solved. So does stopping the small Docker lab. To keep it, press "Your record" on the page first, and download your case file.

### Clean up what is left

After that, Docker still has the lab's images, about 1.4 GB, and the project's folder has the programs that were built. From the project's folder, type:

```sh
scripts/clean.sh
```

It shows what can go and what stays, with the size of each. It deletes nothing until you type `yes`. Your record, your saved recordings and your EVE-NG lab files stay. To delete those as well, and the Docker lab, type `scripts/clean.sh --everything`.

For an EVE-NG server, type `scripts/clean.sh <server>`. It keeps every image that a lab on the server still needs, so delete the lab in EVE-NG first.

Three images come from others: `golang`, `alpine` and `frr`. Your own projects may use them too, so the script shows them and leaves them alone.

### Undo the Linux permission

This is only for Linux without Docker. It takes back the permission to record packets that you gave `tcpdump` in step 2 of [Your computer](#your-computer). In a terminal, type:

```sh
sudo setcap -r "$(command -v tcpdump)"
```

To check it, type `getcap "$(command -v tcpdump)"`. It prints nothing when the permission is gone.

## If it doesn't start

| What you see | What to do |
|---|---|
| "port 8080 is already in use", or 8090 or 8092. Docker says "address already in use" | Another copy of the lab is running on this computer, or another program uses that port. Find its window and stop it |
| Docker says "permission denied" | On Linux, type `sudo` and a space in front of the command |
| Docker says "Cannot connect to the Docker daemon" | Docker isn't running. On a Mac or Windows, open Docker Desktop and wait until it says it is running |
| "There is an older lab here" | You started another version before. Download your case file from it if you want to keep it, then type `scripts/docker.sh remove` |
| "can't reach eve-ng with ssh" | Type `ssh eve-ng true`. If that fails too, check that the server is on, and your VPN if you use one. If it asks for a password, [give your server a name](#give-your-eve-ng-server-a-name) again |
| "the lab isn't running" | In EVE-NG, open the lab and start all the machines |
| "more than one lab with a desk is running" | Stop the machines of the other lab in EVE-NG. An older version counts too |
| "Waiting for the machines" for more than five minutes | The bar shows how many machines are ready. In EVE-NG, 9 or 10 of 11 means that a router isn't answering: stop both on the map and start them again. The map can show one as running when it is off. In Docker, type `scripts/docker.sh stop`, then `start` |
| "The start has failed, so the machines are stopped again" | The line above it says which machine it was, and why. Nothing is left running, so you can type `scripts/docker.sh start` again |
| A router doesn't start in EVE-NG | The Cisco image is missing, or in the wrong place. See step 1 of [EVE-NG, full](#eve-ng-full) |
| "Packets aren't being recorded" | Your computer doesn't allow it yet. See step 2 of [Your computer](#your-computer), then start the lesson or case again |

If the lab runs but something in it puzzles you, look in the manual under "When something doesn't work".

## What is in the lab

The six lessons explain how a card payment works. Nothing is broken in them. Then each case breaks the running system, and you get a complaint in the words of a store manager, a customer or an auditor. You find the evidence in logs, packets and router commands, change the real settings, and press Check. A shortcut that leaves the system unsafe doesn't count. Every case has four or five hints.

| Track | Cases | What you practise |
|---|---|---|
| Networks and servers | 3 | Finding which part is at fault, reading TCP, proving that it is or isn't the network |
| Payments | 3 | Response codes, PIN keys, cancels, offline losses |
| Security | 4 | Finding exposed card data, spotting fraud, encryption, certificates |
| Terminal settings | 3 | "Connection refused" that fixes itself, signatures, bad advice |
| The switch | 3 | Routing by card number, on-us and us-on-them, auth numbers, settlement, who sent a response code |
| The network (full lab) | 6 | Firewall rules, a backup line that must take over, routes, packet size, guest Wi-Fi, a false route. Each with its price for the shop |
| On shift | 1 | Six security alerts in one queue: which are real, which are harmless, and why |

You read the evidence with tools you will meet at work: Wireshark, `openssl`, `grep` and plain log files. The answers are in the `drills` folder, so don't read its code first.

**What you take away.** You can download a case file with each complaint, its cause, and the update, change record and alarm you wrote. It is a practice record, not a certificate. Each solved case also shows where it fits in the lists that security teams use:

- Attacks: [MITRE ATT&CK](https://attack.mitre.org) and the [MITRE Fight Fraud Framework](https://ctid.mitre.org/fightfraud)
- Card security rules: [PCI DSS](https://www.pcisecuritystandards.org/document_library/) 4.0.1, by requirement number
- Jobs: the [NICE Framework](https://niccs.cisa.gov/tools/nice-framework) work roles

These links are this project's own reading. None of those organisations made or approved the lab, and it isn't certified against any payment standard.

## Read more

| If you want to | Read |
|---|---|
| Use the lab, and understand how a payment works | [The user manual](docs/user-manual.pdf) |
| See the network: addresses, firewall rules, Cisco and Linux routers, test results | [The network lab](network/README.md) |
| See how it is built, run one part on its own, or know its limits | [How it is built](docs/how-it-is-built.md) |
| Report a security problem | [Report a security problem](SECURITY.md) |

## Credits

Built by Sharquille Andrew, with these AI models:

- Claude Opus 5.6 (Anthropic)
- GPT-6.2 Sol, GPT-6.3 Astra and GPT-5.6 Luna (OpenAI)
- Kimi K3 (Moonshot AI) and DeepSeek V4.1 Flash (DeepSeek), through OpenCode

## Licence

Copyright 2026 Sharquille Andrew. You may use, change and share this project under the [Apache License 2.0](LICENSE). It comes with no guarantee. The Cisco router software isn't part of it. The typefaces, Newsreader and Karla, have [a licence of their own](look/files/OFL.txt).
