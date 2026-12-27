# Tests at night

One command tests what is new since the last night, one VM at a time, and writes a report. It decides by fixed checks: files fetched, text on the screen, pictures compared by numbers, exit codes. No AI, no account, no message to anybody.

    go run ./e2e/night run        # what is new
    go run ./e2e/night list       # only show what would run
    go run ./e2e/night run alpine # cases with this in their name, new or not

| New | Runs |
|---|---|
| a commit on the branch | the build, Go tests, vet, the short VM tests |
| a version of an image | the start of this image: UEFI, BIOS, Secure Boot where there is a shim, each option |
| nothing | nothing |

The start test goes through the boot menu, waits for the installer or the shell, compares the page of the web UI with the screen of the VM, and tries mouse and keys. Tools have to see a virtual disk. An image without its screen in the web UI only has to load its files and show its first screen (TestBoot).

Before the first case, a check of some seconds looks whether the tests find all their files. If not, nothing else runs.

What is red runs once more at the end, and counts only when it is red again. It comes back with the next commit or the next version, not each night.

| Before a release, by name | Runs |
|---|---|
| `night run install` | the whole installation of every image that has answers for it |
| `night run release` | ShredOS erases a virtual disk, ZFSBootMenu starts a system from ZFS, the full suite |

A new major version of an image also gets the whole installation: it ends, the system starts twice from the disk, and nothing of the network boot is left in it. Quick install runs for each system that has a new image.

When the machine crashes during a night, the next run says so, reports what was done until then, and goes on with the rest. The case that ran comes last. After two crashes it is red and does not start again until something is new.

## Files

Everything is in `/var/tmp/pxechamp-night` (`--dir`):

- `config.json`: the repository and all limits; written at the first run
- `quick/`: the images of Quick install
- `state.json`: what was tested last
- `reports/latest.html`: the report of the last run, one file with the pictures of the red ones
- `reports/NIGHT/CASE/`: log, steps and pictures of each case
- `data/`: the images. The old version goes when a new one is there, and tested images go when `disk_gib` is reached.

| Limit | Meaning |
|---|---|
| `until` | everything stops at this time; what did not run is next the night after |
| `vm_mib` | RAM of the biggest VM, images that need more are left out and named in the report |
| `free_mib` | when less memory is free, the VM of the test is stopped |
| `disk_gib` | of all images together |
| `weekly` | images with a new version each day, tested once a week |
| `skip` | images that are left out |

## The machine

It needs KVM, sudo without a password, git, Go, Node, and the packages of the e2e tests (qemu-system-x86, ovmf, dnsmasq-base, zbar-tools, curl, socat). The VMs run in network namespaces of their own that do not reach the network of the machine. Their disks are files. Only an installer that needs the internet gets an HTTP proxy, which refuses private addresses.
