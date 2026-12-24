# Local timing services on Raspberry Pi 5

These are snapshots of the custom systemd units and helpers used by the
[reference setup](README.md). The GPSD connection uses `localhost` here.
The separate CPU affinity drop-ins, Chrony device dependency and
`ptp4l-gm.conf` are documented in the setup guide.

The services depend on the device names, time scales and paths in that
guide. Review them before adapting the examples. The helpers run as root
and should only be writable by root. The Python helper uses Python 3.11
and the distribution's Chrony and LinuxPTP command-line tools.

## Systemd units

### phc2sys-gm.service

`/etc/systemd/system/phc2sys-gm.service`

```ini
[Unit]
Description=Synchronize eth0 PTP Hardware Clock from PPS-disciplined system clock
Documentation=man:phc2sys(8)
After=chrony.service network-online.target
Wants=network-online.target
Requires=chrony.service

[Service]
Type=simple
ExecStart=/usr/sbin/phc2sys -s CLOCK_REALTIME -c eth0 -O 37 -m -N 8 -R 16 -u 160 -q
Restart=on-failure
RestartSec=3

NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full

[Install]
WantedBy=multi-user.target```

### ptp4l-gm.service

`/etc/systemd/system/ptp4l-gm.service`

```ini
[Unit]
Description=PTP grandmaster on eth0
Documentation=man:ptp4l(8)
After=network-online.target phc2sys-gm.service
Wants=network-online.target phc2sys-gm.service

[Service]
Type=simple
ExecStart=/usr/sbin/ptp4l -f /etc/linuxptp/ptp4l-gm.conf -i eth0 -H
Restart=on-failure
RestartSec=3

NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full

[Install]
WantedBy=multi-user.target
```

### pi5-cpu-performance.service

`/etc/systemd/system/pi5-cpu-performance.service`

```ini
[Unit]
Description=Use performance governor on Raspberry Pi 5
ConditionPathExists=/sys/devices/system/cpu/cpufreq/policy0/scaling_governor

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -c 'echo performance > /sys/devices/system/cpu/cpufreq/policy0/scaling_governor'
ExecStop=/bin/sh -c 'echo ondemand > /sys/devices/system/cpu/cpufreq/policy0/scaling_governor'

[Install]
WantedBy=multi-user.target
```

### pi5-pps-affinity.service

`/etc/systemd/system/pi5-pps-affinity.service`

```ini
[Unit]
Description=Route the GPIO PPS interrupt to CPU 3
After=systemd-modules-load.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/pi5-pps-affinity
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
```

### ptp-gm-status.service

`/etc/systemd/system/ptp-gm-status.service`

```ini
[Unit]
Description=Update PTP grandmaster quality from Chrony, GNSS and PHC
After=ptp4l-gm.service chrony.service gpsd.service phc2sys-gm.service
Wants=ptp4l-gm.service
StartLimitIntervalSec=0

[Service]
Type=simple
ExecStart=/usr/local/sbin/ptp-gm-status
ExecStopPost=-/usr/local/sbin/ptp-gm-status --reset
Restart=always
RestartSec=5
WatchdogSec=25
TimeoutStopSec=10
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_UNIX AF_INET
IPAddressDeny=any
IPAddressAllow=localhost
CPUAffinity=0

[Install]
WantedBy=multi-user.target
```

## Helper scripts

### pi5-pps-affinity

`/usr/local/sbin/pi5-pps-affinity`

```sh
#!/bin/sh
set -eu
# Discover the IRQ by the GPIO PPS device name, not its boot-specific number.
for attempt in $(seq 1 30); do
    if [ -r /sys/class/pps/pps0/name ]; then
        name=$(cat /sys/class/pps/pps0/name)
        case "$name" in pps@*) ;; *) echo "Unexpected PPS source: $name" >&2; exit 1;; esac
        irq=$(awk -v name="$name" '$NF == name && $1 ~ /^[0-9]+:$/ {sub(/:$/, "", $1); print $1}' /proc/interrupts)
        case "$irq" in
            *[!0-9]*|'') ;;
            *)
                path=/proc/irq/$irq/smp_affinity_list
                echo 3 > "$path"
                test "$(cat "$path")" = 3
                for comm in /proc/[0-9]*/comm; do
                    read -r thread < "$comm" || continue
                    if [ "$thread" = "irq/$irq-$name" ]; then
                        pid=${comm#/proc/}
                        /usr/bin/taskset -pc 3 "${pid%/comm}"
                        break
                    fi
                done
                echo "$name IRQ $irq on CPU 3"
                exit 0;;
        esac
    fi
    sleep 1
done
echo "GPIO PPS IRQ unavailable" >&2
exit 1
```

### ptp-gm-status

`/usr/local/sbin/ptp-gm-status`

```python
#!/usr/bin/python3
"""Publish the quality of this Pi's local PTP grandmaster via the local UDS."""
import datetime
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import time

PMC = ["/usr/sbin/pmc", "-u", "-b", "0"]
DATA = "GRANDMASTER_SETTINGS_NP"
# Must agree with the configured phc2sys -O. Never assert a mismatching offset.
OFFSET = 37

def run(*args):
    return subprocess.check_output(args, text=True, timeout=2).strip()

def gps_ok():
    with socket.create_connection(("localhost", 2947), 1) as sock:
        sock.sendall(b'?WATCH={"enable":true,"json":true};?POLL;\n')
        with sock.makefile() as stream:
            for _ in range(20):
                report = json.loads(stream.readline(65536))
                if report.get("class") == "POLL":
                    for fix in report.get("tpv", []):
                        if fix.get("mode", 0) < 2 or fix.get("leapseconds") != OFFSET - 19:
                            continue
                        stamp = datetime.datetime.fromisoformat(fix["time"].replace("Z", "+00:00"))
                        if abs(time.time() - stamp.timestamp()) < 3:
                            return True
                    break
    return False

def aligned():
    if run("systemctl", "is-active", "phc2sys-gm.service") != "active":
        return False
    fd = os.open("/dev/ptp0", os.O_RDONLY)
    try:
        # Bracket the PHC read to reject scheduler delays.
        for _ in range(5):
            before = time.time_ns()
            phc = time.clock_gettime_ns((~fd << 3) | 3)
            tai = time.clock_gettime_ns(time.CLOCK_TAI)
            after = time.time_ns()
            if 0 <= after-before < 100000:
                return abs(phc-tai) < 200000 and abs(tai-before-OFFSET*10**9) < 200000
        return False
    finally:
        os.close(fd)

def classify(track, sources, now):
    if track[13] != "Normal" or not 0 <= now - float(track[3]) < 2*float(track[12])+10:
        return "local"
    for row in sources:
        if row[1] != "*":
            continue
        if row[0] == "^" and 1 < int(track[2]) < 10 and int(row[6]) < 2**(int(row[4])+1)+10:
            return "ntp"
        if (row[:3] == ["#", "*", "PPS"] and track[1:3] == ["PPS","1"]
                and int(row[6]) <= 24 and abs(float(track[4])) < .001
                and abs(float(track[5])) < .001):
            return "gps"
    return "local"

def observe():
    track = run("chronyc", "-c", "-n", "tracking").split(",")
    sources = [r.split(",") for r in run("chronyc","-c","-n","sources").splitlines()]
    state = classify(track, sources, time.time())
    if state == "local" or not aligned():
        return "local"
    if state == "gps":
        pulse = float(Path("/sys/class/pps/pps0/assert").read_text().split("#")[0])
        if not 0 <= time.time()-pulse < 2.5 or not gps_ok():
            return "local"
    return state

def settings(state):
    locked = int(state == "gps")
    return dict(clockClass=6 if locked else 248, clockAccuracy=0xfe,
        offsetScaledLogVariance=0xffff, currentUtcOffset=OFFSET, leap61=0, leap59=0,
        currentUtcOffsetValid=int(state != "local"), ptpTimescale=1,
        timeTraceable=locked, frequencyTraceable=locked,
        timeSource={"gps":0x20,"local":0xa0,"ntp":0x50}[state])

def readback():
    fields = {}
    for line in run(*PMC,"GET "+DATA).splitlines():
        tokens = line.split()
        if len(tokens)==2 and tokens[0] in settings("local"):
            fields[tokens[0]] = int(tokens[1],0)
    if len(fields) != len(settings("local")):
        raise RuntimeError("incomplete response from ptp4l")
    return fields

def apply(state):
    wanted = settings(state)
    if readback() == wanted:
        return
    values = " ".join(f"{k} {v:#x}" if k in ("clockAccuracy","offsetScaledLogVariance","timeSource")
                      else f"{k} {v}" for k,v in wanted.items())
    run(*PMC, "SET "+DATA+" "+values)
    if readback() != wanted:
        raise RuntimeError("ptp4l did not accept "+state)
    print("PTP state:",state,flush=True)

def main():
    previous = None
    last_error = None
    while True:
        try:
            state = observe()
            last_error = None
        except Exception as exc:
            state = "local"
            if str(exc) != last_error:
                print("Source unavailable:",exc,flush=True)
                last_error = str(exc)
        # Degrade immediately, qualify a new source on two consecutive polls.
        apply(state if state == previous else "local")
        previous = state
        if "NOTIFY_SOCKET" in os.environ:
            with socket.socket(socket.AF_UNIX,socket.SOCK_DGRAM) as sock:
                sock.sendto(b"WATCHDOG=1",os.environ["NOTIFY_SOCKET"].replace("@","\0",1))
        time.sleep(3)

if __name__ == "__main__":
    if sys.argv[1:] == ["--reset"]:
        apply("local")
    elif sys.argv[1:] == ["--check"]:
        print(observe(),readback())
    else:
        main()

```
