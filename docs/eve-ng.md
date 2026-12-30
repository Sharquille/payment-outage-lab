# Run the lab in EVE-NG

You need EVE-NG Pro, and [Go](https://go.dev/dl/) on your own computer. There are two sizes:

| | Full | Small |
|---|---|---|
| What you get | 6 lessons and 23 cases, on 12 machines with a map | 6 lessons and 17 cases, on one machine |
| Cisco image | Your own CSR1000v, version 17.03.05 | Not needed |
| Free memory on the server | 11 GB | 2 GB |
| Processors | 4 | 2 |
| Free disk space | 5 GB | 4 GB |
| Ready in | 2 minutes | Under half a minute |

First do the two steps under [Before you start](#before-you-start). Then follow [The full lab](#the-full-lab) or [The small lab](#the-small-lab).

## Before you start

### Give your server a name

The lab's scripts reach your server as `eve-ng`, without a password. In a terminal on your own computer, type `ssh eve-ng true`. If it prints nothing and asks for nothing, this is already done.

If not, do this once:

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

4. Type `ssh eve-ng true` again. Now it should print nothing and ask for nothing.

### Copy the project to the server

1. Get the project on your own computer. On the [project page](../README.md), press the green **Code** button, then **Download ZIP**. Open the ZIP, and rename the folder from `payment-outage-lab-main` to `payment-outage-lab`. If you use Git, `git clone https://github.com/Sharquille/payment-outage-lab.git` does the same.
2. Open a terminal in the folder that `payment-outage-lab` is in, such as Downloads. To get there, type `cd` and a space, drag that folder into the terminal, and press Enter.
3. Copy the project:

   ```sh
   scp -r payment-outage-lab eve-ng:
   ```

## The full lab

1. Put your Cisco image on the server at exactly this place. The project has no Cisco software in it:

   ```text
   /opt/unetlab/addons/qemu/csr1000vng-universalk9.17.03.05-serial/virtioa.qcow2
   ```

2. Type `ssh eve-ng` to go to the server. There, let EVE-NG use the image:

   ```sh
   sudo /opt/unetlab/wrappers/unl_wrapper -a fixpermissions
   ```

3. Still on the server, build the machines. This takes a few minutes and needs the internet:

   ```sh
   cd payment-outage-lab
   for app in bank gateway pos switch settings guest isp desk; do
     docker -H tcp://127.0.0.1:4243 build --target "$app" -t "payment-lab-$app:0.6.6" .
   done
   ```

   When it is finished, type `exit` to go back to your own computer.

4. On your computer, go into the project's folder and make the lab file:

   ```sh
   cd payment-outage-lab
   go run ./cmd/labfile
   ```

5. In EVE-NG's file list, press Import and choose `eve/payment-lab-0-6-6.zip` from the project's folder.
6. Open the lab. In the menu on the left, choose More actions, then Start all nodes.
7. Click `desk` on the map. Its screen has the lab's page, Wireshark and a terminal, so there is nothing else to install.

[![Steps 6 and 7: More actions, Start all nodes, a click on desk, and the lab's page when the routers are ready](videos/setup.gif)](videos/setup.mp4)

*Steps 6 and 7, sped up. The [full video](videos/setup.mp4) takes less than a minute, with the wait for the routers cut out.*

The page waits about two minutes for the routers. When it says "0 of 29 solved", [do your first lesson](../README.md#do-your-first-lesson).

Keep the zip file to yourself, because it holds the keys to the lab's machines. Each time you run `labfile`, it makes new keys. Cisco no longer updates this router software, so keep it inside the lab.

## The small lab

1. Type `ssh eve-ng` to go to the server. There, build the machine. This takes a few minutes and needs the internet:

   ```sh
   cd payment-outage-lab
   docker -H tcp://127.0.0.1:4243 build --target desk -t payment-lab-desk:0.6.6 .
   ```

   When it is finished, type `exit` to go back to your own computer.

2. On your computer, go into the project's folder and make the lab file:

   ```sh
   cd payment-outage-lab
   go run ./cmd/labfile
   ```

3. In EVE-NG's file list, press Import and choose `eve/payment-lab-small-0-6-6.zip` from the project's folder. Keep this file to yourself too.
4. Open the lab, start `desk`, and click it.

When the page says "0 of 23 solved", [do your first lesson](../README.md#do-your-first-lesson).

## Use your own browser instead of the desk

This is optional, and works with both sizes. The machines stay in EVE-NG, and you work on your own computer. Install [Wireshark](https://www.wireshark.org) there first. Then, in the project's folder, type:

```sh
scripts/eve.sh eve-ng
```

The page opens in your browser. Leave the terminal window open while you work, and press Ctrl-C when you're done. The lab in EVE-NG keeps running.

Everything travels inside your `ssh` connection. It also works over a VPN such as Tailscale, and nobody else on your network can open the pages.

## Stop it or remove it

To stop, choose More actions, then Stop all nodes. To go on another day, choose Start all nodes. Your progress stays.

To remove the lab, delete it in EVE-NG's file list. That deletes your record too, so press "Your record" on the lab's page first if you want to download it. Then clean up the server. In the project's folder on your own computer, type:

```sh
scripts/clean.sh eve-ng
```

It shows what can go, and deletes nothing until you type `yes`. It keeps every image that another lab on the server still needs.

If something doesn't work, see [Help with the set-up](help.md#if-it-doesnt-start).
