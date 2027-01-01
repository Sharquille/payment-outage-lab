# The small lab

The small lab runs on one machine. It has all 8 lessons and 24 of the 30 cases. The other six are about routers, and it has none.

- [With Docker](#with-docker), on any computer that runs Docker
- [Without Docker](#without-docker), on a Mac or Linux

First get the project. On the [project page](../README.md), press the green **Code** button, then **Download ZIP**, and open the ZIP. Then open a terminal, type `cd` and a space, drag the project's folder into the terminal, and press Enter. All commands below are for that folder.

## With Docker

You need Docker 28 or later, 1 GB of free memory and 4 GB of free disk space.

1. Build the lab. You do this once, and it needs the internet:

   ```sh
   docker build -t payment-lab .
   ```

2. Start it. This works the same in a terminal on Windows, Mac and Linux:

   ```sh
   docker run -d --init --name payment-lab --hostname desk --memory 1g --cpus 1 --log-opt max-size=1m -p 127.0.0.1:8090:8090 -p 127.0.0.1:8080:8080 -p 127.0.0.1:8092:8092 payment-lab
   ```

3. Open `http://127.0.0.1:8090` in your browser. The page should say "0 of 32 solved".
Everything you need is on that page.

Now [do your first lesson](../README.md#do-your-first-lesson).

If you would like to work as engineers do, install [Wireshark](https://www.wireshark.org), and type this to get inside the lab. You don't need it for any lesson or case:

```sh
docker exec -it -u desk -w /lab/drill-lab payment-lab sh -l
```

`docker stop payment-lab` stops the lab, and `docker start payment-lab` starts it again. In Docker Desktop, the button next to **payment-lab** under Containers does the same. Your progress stays.

To remove the lab, type the two commands below. **This also deletes your progress.** To keep a record of it, press "Your record" on the page first, and download your case file.

```sh
docker rm -f payment-lab
```

```sh
docker image rm payment-lab
```

## Without Docker

You need a Mac or Linux, 1 GB of free memory and 1.5 GB of free disk space.

1. Install [Go](https://go.dev/dl/) 1.27.5 or later, and [Wireshark](https://www.wireshark.org).
2. Allow the lab to record packets. You do this once:
   - On a Mac, run **Install ChmodBPF**, which comes in the Wireshark download. The other two tools, `tcpdump` and `jq`, are already on a recent Mac.
   - On Linux, install `tcpdump`, `tshark` and `jq`. Then type the command below. From then on, everyone who uses this computer can record its network traffic, also outside the lab. If you share the computer, use Docker instead. You can [undo this](#undo-the-linux-permission) at any time.

     ```sh
     sudo setcap cap_net_raw+ep "$(command -v tcpdump)"
     ```

3. Start the lab. The first start takes a minute:

   ```sh
   scripts/drills.sh
   ```

Your browser opens a page that says "0 of 32 solved". Now [do your first lesson](../README.md#do-your-first-lesson).

To stop, press Ctrl-C in the terminal window. Your progress stays, and `scripts/drills.sh` starts the lab again. To remove it, see [Remove the lab](help.md#remove-the-lab).

### Undo the Linux permission

This takes back the permission that you gave `tcpdump` in step 2:

```sh
sudo setcap -r "$(command -v tcpdump)"
```

To check it, type `getcap "$(command -v tcpdump)"`. It prints nothing when the permission is gone.
