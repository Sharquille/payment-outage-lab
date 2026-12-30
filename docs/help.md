# Help with the set-up

- [If it doesn't start](#if-it-doesnt-start)
- [How big a computer you need](#how-big-a-computer-you-need)
- [Remove the lab](#remove-the-lab)

If the lab runs but something in it puzzles you, look in the [user manual](user-manual.pdf) under "When something doesn't work".

## If it doesn't start

### In any set-up

| What you see | What to do |
|---|---|
| "port 8080 is already in use", or 8090 or 8092. Docker says "address already in use" | Another copy of the lab is running on this computer, or another program uses that port. Find its window and stop it |
| "Waiting for the machines" for more than five minutes | The bar shows how many machines are ready. In EVE-NG, 9 or 10 of 11 means that a router isn't answering: stop both on the map and start them again. The map can show one as running when it is off. In Docker, type `scripts/docker.sh stop`, then `start` |
| "Packets aren't being recorded" | Your computer doesn't allow it yet. See step 2 of [Without Docker](small-lab.md#without-docker), then start the lesson or case again |

### In Docker

| What you see | What to do |
|---|---|
| Docker says "permission denied" | On Linux, type `sudo` and a space in front of the command |
| Docker says "Cannot connect to the Docker daemon" | Docker isn't running. On a Mac or Windows, open Docker Desktop and wait until it says it is running |
| "There is an older lab here" | You started another version before. Download your case file from it if you want to keep it, then type `scripts/docker.sh remove` |
| "The start has failed, so the machines are stopped again" | The line above it says which machine it was, and why. Nothing is left running, so you can type `scripts/docker.sh start` again |

### In EVE-NG

| What you see | What to do |
|---|---|
| "can't reach eve-ng with ssh" | Type `ssh eve-ng true`. If that fails too, check that the server is on, and your VPN if you use one. If it asks for a password, [give your server a name](eve-ng.md#give-your-server-a-name) again |
| "the lab isn't running" | In EVE-NG, open the lab and start all the machines |
| "more than one lab with a desk is running" | Stop the machines of the other lab in EVE-NG. An older version counts too |
| A router doesn't start in EVE-NG | The Cisco image is missing, or in the wrong place. See step 1 of [The full lab](eve-ng.md#the-full-lab) |

## How big a computer you need

| Set-up | Processors | Free memory | Memory it really uses | Free disk | Ready in |
|---|---|---|---|---|---|
| Docker, full | 2 | 1 GB | About 200 MB | 3 GB to build it, 1.4 GB afterwards | 5 seconds |
| Docker, small | 1 | 1 GB | About 20 MB | 3 GB to build it, 1.2 GB afterwards | 1 second |
| EVE-NG, full | 4 | 11 GB | About 9 GB, of which 8 GB is the two Cisco routers | 4 GB to build it, 2.5 GB afterwards | 2 minutes |
| EVE-NG, small | 2 | 2 GB | About 600 MB | 3 GB to build it, 1.2 GB afterwards | Under half a minute |
| Without Docker | 1 | 1 GB | About 100 MB | 500 MB, besides Go and Wireshark | 1 second |

- For EVE-NG, these numbers are for the server. It has only been tested on a server with 16 processors, so the number of processors is advice.
- The spare memory is for when you check an alarm and Wireshark reads the whole recording. Wireshark and the browser on your own computer come on top.
- Keep about 1 GB of disk free besides these numbers. A case normally writes a few megabytes, and never more than about 1 GB, however long you leave it open.
- Every machine in Docker and EVE-NG has a memory limit, so a mistake in one can't use up the whole computer.
- If nobody uses a case for 8 hours, it stops by itself.

[What it uses](how-it-is-built.md#what-it-uses) has the numbers for each machine, and every limit.

## Remove the lab

This also deletes your record of what you solved. To keep it, press "Your record" on the lab's page first, and download your case file.

1. Remove the lab itself:

   | Set-up | What to do |
   |---|---|
   | Docker, full | In the project's folder, type `scripts/docker.sh remove` |
   | Docker, small | Press Ctrl-C in its terminal window. It removes itself |
   | Without Docker | Press Ctrl-C in its terminal window |
   | EVE-NG | [Delete it in EVE-NG](eve-ng.md#stop-it-or-remove-it), and clean up the server from there |

2. Clean up what is left. Docker still has the lab's images, about 1.4 GB, and the project's folder has the programs that were built. In the project's folder, type:

   ```sh
   scripts/clean.sh
   ```

   It shows what can go and what stays, and deletes nothing until you type `yes`. Your saved recordings, your EVE-NG lab files and any record in this folder stay. To delete those as well, type `scripts/clean.sh --everything`.

3. Delete the project's folder.

If you gave `tcpdump` a permission on Linux, you can [undo that](small-lab.md#undo-the-linux-permission) too.

The clean-up leaves three images that others make: `golang`, `alpine` and `frr`. Your own projects may use them.
