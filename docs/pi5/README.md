# Raspberry Pi 5 timing setup

This is a reference for a Raspberry Pi 5 serving NTP and PTP from a GNSS
receiver. TIM reads the timing services and displays their measurements.
Closing TIM leaves synchronization running.

```text
u-blox M10
  UART0 ──────► gpsd ─── SHM 0 ──┐
  GPIO 18 PPS ► /dev/pps0 ────────┴─► chronyd ──► Linux CLOCK_REALTIME
                                          │                │
                                      NTP clients     phc2sys (16 Hz)
                                                           ▼
                                                   eth0 PHC /dev/ptp0
                                                           │
                                                     ptp4l (4 Hz)
                                                           ▼
                                                       PTP clients
```

The [local units and helper scripts](services.md) supplement the distribution
packages. The excerpts below omit network addresses, access rules, upstream
server names and installation identifiers. They describe the running setup.
Keep the distribution defaults and choose upstream sources and client access
rules for your own network.

## Hardware and software

| Component | Reference setup |
| --- | --- |
| Operating system | Debian 12 Bookworm, Raspberry Pi Linux 6.12 |
| Timing software | GPSD 3.22, Chrony 4.3, LinuxPTP 3.1.1 |
| GNSS | u-blox M10, ROM SPG 5.10, UBX protocol 34.10, 1 Hz |
| Serial data | UART0, `/dev/serial0` → `/dev/ttyAMA0`, 9600 baud, 8N1 |
| Pulse per second | GPIO 18 (BCM numbering), Linux `pps-gpio`, `/dev/pps0` |
| Wired Ethernet | `eth0`, gigabit full duplex, Broadcom BCM54213PE PHY |
| Hardware timestamping | `macb` driver, transmit and receive, `gem-ptp-timer` PHC |

The receiver reports its firmware family. The exact module variant is
unknown. The Ethernet PHY is the physical transceiver. The PTP hardware
clock (PHC) is the timer exposed by the Ethernet controller driver.

## Receiver and GPSD

Relevant lines in `/boot/firmware/config.txt`

```ini
dtparam=uart0=on
enable_uart=1
dtoverlay=pps-gpio,gpiopin=18
```

UART0 is dedicated to the receiver. Check that the kernel command line
does not assign a serial console to it. The receiver supplies time of day
over UART and the precise second edge on the separate PPS input.

Relevant lines in `/etc/default/gpsd`

```sh
DEVICES="/dev/serial0 /dev/pps0"
GPSD_OPTIONS="-n"
USBAUTO="false"
```

Both `gpsd.socket` and `gpsd.service` are enabled. The [GPSD option
`-n`](https://gpsd.gitlab.io/gpsd/gpsd.html) starts reading the receiver
without waiting for a client. GPSD provides serial time through shared
memory and feeds TIM through its local JSON and raw data interfaces.

## Chrony and the system clock

Timing-related lines from `/etc/chrony/chrony.conf`

```conf
driftfile /var/lib/chrony/chrony.drift
maxupdateskew 100.0
rtcsync
makestep 1 3
leapsectz right/UTC

refclock SHM 0 offset 0.490 delay 0.2 refid NMEA noselect
refclock PPS /dev/pps0 lock NMEA refid PPS poll 3
hwtimestamp eth0
local stratum 10
```

- `NMEA` names the coarse time samples from GPSD. Their observed latency
  varies between about 180 and 810 ms. The 490 ms correction centers
  these two ranges so both identify the same second. With the former
  176 ms correction, late samples caused a one-second PPS error.
  `noselect` keeps serial time out of clock selection while allowing
  Chrony to pair it with PPS. The correction does not shift the PPS edge.
  These settings are specific to the receiver and its message timing.
- `lock NMEA` pairs PPS edges with serial samples to identify the second.
  `poll 3` gives Chrony an eight-second filter interval. The GPIO still
  receives one pulse per second. See the [Chrony 4.3 reference](https://chrony-project.org/doc/4.3/chrony.conf.html#refclock).
- `hwtimestamp eth0` requests hardware timestamps for NTP traffic.
  The service waits for the PHC through the drop-in below.
- Network NTP sources provide fallback. With `local stratum 10`, Chrony
  can also serve local time without an external lock. A running daemon
  alone says nothing about which source it selected.

`/etc/systemd/system/chrony.service.d/10-wait-for-ptp0.conf`

```ini
[Unit]
Requires=dev-ptp0.device
After=dev-ptp0.device
```

Verify the PHC index on a different machine before using this dependency.
If that device never appears, Chrony may fail to start.

## PTP grandmaster

The direction of synchronization matters. Here, Chrony controls the Linux
clock. The local `phc2sys-gm.service` copies system time to the Ethernet
PHC. Running a second servo in the reverse direction would create a loop.

```sh
/usr/sbin/phc2sys -s CLOCK_REALTIME -c eth0 -O 37 -m -N 8 -R 16 -u 160 -q
/usr/sbin/ptp4l -f /etc/linuxptp/ptp4l-gm.conf -i eth0 -H
```

These are the commands run by two separate services. Avoid starting
duplicates. [phc2sys](https://www.linuxptp.org/documentation/phc2sys/)
uses the fastest of eight readings per update, updates 16 times per second
and logs a summary every 160 updates (about ten seconds). TIM reads the
journal for these exact service names.

**Leap-second maintenance.** The PHC uses the continuous PTP time scale.
The installed `-O 37` sets it 37 seconds ahead of UTC. Both this argument
and `OFFSET` in the status helper are fixed. Review both before a leap
second. The helper clears both leap flags and withdraws GPS status if
Chrony reports a leap warning. It does not implement leap transitions.
See [NIST on UTC and TAI](https://www.nist.gov/pml/time-and-frequency-division/time-realization/leap-seconds).

`/etc/linuxptp/ptp4l-gm.conf`

```ini
[global]
time_stamping           hardware
network_transport       UDPv4
delay_mechanism         E2E
slaveOnly               0
priority1               10
priority2               10
logSyncInterval         -2
logAnnounceInterval     1
announceReceiptTimeout  3
logMinDelayReqInterval  0
summary_interval        6

[eth0]
```

The default domain is 0. [ptp4l](https://www.linuxptp.org/documentation/ptp4l/)
sends Sync every 250 ms (4 Hz) and Announce every two seconds. The minimum
mean Delay Request interval remains one second. Clients use the same
domain, transport and end-to-end delay mechanism. Lower priority numbers
favor this server in master selection. The priorities stay at 10 during
fallback, so another master is not guaranteed to take over on GPS loss.

### Clock quality sent to clients

The local `ptp-gm-status.service` checks Chrony, GPSD, the kernel PPS
timestamp, `phc2sys-gm` and the PHC. It reads and updates
`GRANDMASTER_SETTINGS_NP` through the local management socket.
It samples about every three seconds, requires two consecutive positive
checks to qualify a source and falls back to local status on a failed check.

| State | Class | Time source | UTC offset valid | Time and frequency traceable |
| --- | ---: | --- | --- | --- |
| GPS fix, PPS selected, clocks aligned | 6 | GNSS `0x20` | Yes | Yes |
| Network NTP selected, clocks aligned | 248 | NTP `0x50` | Yes | No |
| Local, stale, inconsistent or unavailable | 248 | Internal `0xa0` | No | No |

The helper leaves `clockAccuracy` at `0xfe` (unknown). Traceability flags
describe the selected source. They do not certify an absolute accuracy
against UTC. The helper changes announcements only. The clock servos
continue to run independently.

## CPU and interrupt placement

| CPU | Explicit binding |
| ---: | --- |
| 0 | PTP status helper |
| 1 | `ptp4l-gm` and `phc2sys-gm` |
| 2 | `gpsd` |
| 3 | `chrony`, GPIO PPS interrupt and its kernel thread |

Ethernet and UART interrupts were observed on CPU 0. The setup leaves
their routing alone. All cores remain available to ordinary processes.

Each of the four timing daemons has a drop-in under
`/etc/systemd/system/<unit>.service.d/70-time-affinity.conf`.
For example, Chrony uses the following block. Use the corresponding CPU
from the table for each other unit.

```ini
[Service]
CPUAffinity=3
```

Two local one-shot services apply the remaining settings at boot.

- `pi5-pps-affinity.service` matches the PPS device name to the interrupt
  in `/proc/interrupts`, sets its CPU mask and binds the matching IRQ
  thread when present. The interrupt number can change across boots.
- `pi5-cpu-performance.service` selects the performance governor for the
  shared policy covering all four cores. The configured maximum is 2.4 GHz.
  Stopping this unit restores `ondemand`. Cooling and power limits still apply.

## Verification

Run these read-only checks on the server. Some output contains local
identifiers, network addresses or position data. Redact it before sharing.

```sh
readlink -f /dev/serial0
cat /sys/class/pps/pps0/name
grep 'pps@' /proc/interrupts
sleep 2
grep 'pps@' /proc/interrupts
chronyc tracking
chronyc -n sources
chronyc -n sourcestats
ethtool -T eth0
cat /sys/class/ptp/ptp0/clock_name
systemctl show chrony gpsd ptp4l-gm phc2sys-gm -p Id -p CPUAffinity
cat /sys/devices/system/cpu/cpufreq/policy0/scaling_governor
sudo /usr/local/sbin/ptp-gm-status --check
sudo pmc -u -b 0 'GET PORT_DATA_SET' 'GET GRANDMASTER_SETTINGS_NP'
sudo pmc -u -b 0 'GET PORT_STATS_NP'
journalctl -u phc2sys-gm -n 5 --no-pager
```

| Check | Healthy result or next step |
| --- | --- |
| PPS input | CPU 3 counter increases about once a second. Old counts on other cores persist. |
| Chrony | Look for `#* PPS`, stratum 1 and normal leap status. If PPS pulses arrive but another source wins, check serial time and the GPS fix. |
| Ethernet | Confirm hardware transmit and receive timestamps and PHC index 0. |
| Grandmaster | Expect `MASTER`, Sync interval `-2` and the quality fields above. Compare `tx_Sync` twice, ten seconds apart, for roughly 40 new messages. |
| Client | Compare its `grandmasterIdentity` with the server's `clockIdentity` from `GET DEFAULT_DATA_SET`. Verify `SLAVE` and increasing `rx_Sync`. |
| TIM Overview | PPS compares Linux time with the receiver. The PTP RMS and maximum compare the local PHC with Linux. Delay measures clock reads. Check client logs separately for network performance. |

With this configuration, `#? NMEA` alongside `#* PPS` is expected.
If PPS shows `+1000ms` or `-1000ms`, compare the Clock and Real columns
of `sudo ntpshmmon -n 20` for NTP0 while the system has an independent
time reference. Check both short and long serial delays. Keep the
corrected timing error comfortably below half a second in both cases.
Applying TIM's mean offset delta from just one latency range can break
second numbering in the other.

For a timing comparison, keep the same workload and measurement window.
Exclude service restarts from steady-state results and record any loss of
lock separately. A low RMS on one link cannot establish end-to-end accuracy.
