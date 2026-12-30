# The small lab

The small lab runs on one machine. It has all 6 lessons and 17 of the 23 cases. The other six are about routers, and it has none.

- [With Docker](#with-docker), on any computer that runs Docker
- [Without Docker](#without-docker), on a Mac or Linux

You can also run the small lab [in EVE-NG](eve-ng.md#the-small-lab).

First get the project. On the [project page](../README.md), press the green **Code** button, then **Download ZIP**, and open the ZIP. Then open a terminal, type `cd` and a space, drag the project's folder into the terminal, and press Enter. All commands below are for that folder.

## With Docker

You need Docker 28 or later, 1 GB of free memory and 4 GB of free disk space.

1. Install [Wireshark](https://www.wireshark.org) on your own computer.
2. Build the lab. You do this once, and it needs the internet:

   ```sh
   docker build --target desk -t payment-lab-desk:0.6.6 .
   ```

3. Start it:

   ```sh
   docker run --rm --init --memory 1g --cpus 1 --log-opt max-size=1m --name payment-lab --hostname desk -p 127.0.0.1:8090:8090 -p 127.0.0.1:8080:8080 -p 127.0.0.1:8092:8092 payment-lab-desk:0.6.6
   ```

4. Open `http://127.0.0.1:8090` in your browser. The page should say "0 of 23 solved".
5. Open a second terminal window and type this. It takes you inside the lab, where you read logs and change settings:

   ```sh
   docker exec -it -u desk -w /lab/drill-lab payment-lab sh -l
   ```

   Each line should now start with `desk:`.

Now [do your first lesson](../README.md#do-your-first-lesson).

To stop, press Ctrl-C in the first terminal window. **This also deletes your progress.** To keep a record of it, press "Your record" on the page first, and download your case file. To start again, repeat steps 3 to 5.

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

Your browser opens a page that says "0 of 23 solved". Now [do your first lesson](../README.md#do-your-first-lesson).

To stop, press Ctrl-C in the terminal window. Your progress stays, and `scripts/drills.sh` starts the lab again. To remove it, see [Remove the lab](help.md#remove-the-lab).

### Undo the Linux permission

This takes back the permission that you gave `tcpdump` in step 2:

```sh
sudo setcap -r "$(command -v tcpdump)"
```

To check it, type `getcap "$(command -v tcpdump)"`. It prints nothing when the permission is gone.
