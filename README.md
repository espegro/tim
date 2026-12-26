# TIM — TIme Managment

TIM is a standalone Linux terminal monitor for GNSS, PPS, Chrony and PTP.
Check which clock source is active, follow PPS jitter and see how satellite
reception changes over time. The timing screenshots show live measurements
from a Raspberry Pi 5 running as a stratum 1 time server. Hostnames, network
addresses and receiver coordinates are anonymized. The Aurora map uses
Copenhagen as an example location.

![TIM overview with UTC clock, PPS offsets, GNSS fix, PTP status and Chrony sources](docs/overview.png)

See the [Raspberry Pi 5 timing setup](docs/pi5/README.md) for GNSS, GPIO PPS,
Chrony, hardware PTP, CPU affinity and checks for each clock.

## Screenshots

Select a screenshot to see it at full size. Press `t` in TIM to cycle through the themes.

| Overview · Amber | Sources · Dusk |
| --- | --- |
| [![UTC clock and timing status in Amber](docs/overview-amber.png)](docs/overview-amber.png) | [![Chrony source selection and offsets in Dusk](docs/sources-dusk.png)](docs/sources-dusk.png) |
| **Signals · Classic** | **Position · Amber** |
| [![Satellite health, receiver time accuracy, serial offset and PPS jitter](docs/signals.png)](docs/signals.png) | [![Altitude, magnetic variation and position uncertainty in Amber](docs/position-amber.png)](docs/position-amber.png) |
| **Map · Aurora** | **Statistics · Dusk** |
| [![Regional map centered on Copenhagen](docs/map-aurora.png)](docs/map-aurora.png) | [![Position scatter, clock stability and PPS statistics](docs/stats-dusk.png)](docs/stats-dusk.png) |

## Quick start

On Linux with Go 1.19 or newer, build and run TIM on the machine that
provides the timing data.

```sh
git clone https://github.com/espegro/tim.git
cd tim
CGO_ENABLED=0 go build -o tim .
./tim
```

To run over SSH, use `ssh -t user@host '~/tim/tim'` with your username
and host. Use a UTF-8 terminal of at least 72 × 21 characters.
The large clock appears at 24 rows and starts in UTC on first launch. Press `L`
to swap UTC and local time. TIM saves this choice in `~/.config/tim/clock`
(or `$XDG_CONFIG_HOME/tim/clock`). Use `./tim --local` or `./tim --local=false`
to override it for one session. The date, ISO week and
day of year follow the main clock. Local time uses the time zone of the
machine running TIM, including daylight saving changes. To use Oslo time
on a UTC host, run `TZ=Europe/Oslo ./tim --local`.

| Key | Action |
| --- | --- |
| 1 | Overview of the system clock, NTP, GNSS, PTP and PPS |
| 2 | Chrony sources and selection status |
| 3 | Signals, satellite details and PPS stability |
| 4 | Position, height, estimated errors and motion |
| 5 | Map centered on the GPS fix |
| 6 | Statistics and recording status |
| ↑ / ↓ on Statistics | Select 1 hour, 24 hours, 7 days, 30 days or all history |
| h / j / k / l on Map | Pan west / south / north / east |
| g or Home on Map | Center on GPS and resume following the receiver |
| n | Show or hide names on Map |
| d | Switch to 10 km local detail on Map |
| + / - / 0 | Zoom in, zoom out or reset map scale and follow GPS |
| ← / → or Shift+Tab / Tab | Previous / next tab |
| Space | Next tab |
| L | Swap UTC and local time on the main clock |
| t / T | Next / previous color theme |
| ↑ / ↓, k / j or PgUp / PgDn | Previous / next satellite page on Signals, change the range on Statistics, pan vertically with k / j on Map, otherwise previous / next tab |
| Home / End | First / last satellite page |
| s | Switch between strongest signal first and used satellites first |
| u | Show only satellites in use or show all satellites |
| ? / F1 | Toggle help (also h outside Map) |
| Esc | Close help |
| q / Ctrl+C | Quit |

Run `~/tim/tim -once` for a plain-text snapshot. It collects at least three
seconds of data and waits up to eleven seconds for an RF report. A local map snapshot can wait up to 15 seconds for tiles.

## Local statistics

Run `~/tim/tim -stats` or press 6. Use ↑ / ↓ to change the time range.
A terminal with at least 24 rows shows all fields. TIM records on every tab,
including snapshots, while the process runs. Use `-once -stats` to print a
summary including mean coordinates. Default text snapshots omit coordinates.

TIM saves minute summaries in `~/.local/share/tim/history-v1.jsonl`
(or `$XDG_DATA_HOME/tim/`) and flushes the final partial minute on normal
exit. A crash may lose the current minute. The file contains location and
time information. New directories and files use permissions 0700 and 0600.
Use `-no-history` to skip reading and writing the history file.
The map cache is independent. Use `-offline` to disable tile requests.

Only one instance per data directory records at a time. A second instance
loads existing history and adds its own live samples in memory. If storage
fails, the clock and live measurements still work. Missing or malformed
records are skipped. After 1,440 records age past 30 days they are merged
into an all-time summary. Windows use record end times and update each minute.
No process collects measurements while TIM is closed.

- Survey statistics assume one stationary antenna. Moving the receiver
  changes the mean. Use a different XDG_DATA_HOME for a different site.
  Latitude and longitude are arithmetic means of valid 3D fixes. Horizontal
  RMS measures spread around that mean, not absolute positioning error.
  The scatter plot shows up to 120 recent interval means. North is up.
- PPS jitter is the population standard deviation of raw pulse offsets.
  ADEV uses the second phase difference of consecutive one-second PPS
  triples. A missing pulse breaks the sequence. Gaps count breaks detected
  within a session, excluding downtime between launches.
- Chrony RMS uses distinct normal tracking updates. The temperature slope
  estimates the linear relation between CPU temperature and frequency
  during PPS lock after 30 paired readings with at least 0.5 °C temperature
  standard deviation. CPU temperature is only a proxy for crystal temperature.
- The NMEA residual uses the measured offset while PPS is selected. After
  30 samples the offset delta shows the mean residual as a possible addition
  to the existing setting. Use a period with unchanged configuration.
  TIM never writes Chrony configuration or changes the receiver.
- Satellites and RF indicator are averages of reports from GPSD. A dash
  indicates insufficient data.

## Map and terminal colors

Press 5 or run `~/tim/tim -map`. The north-up map marks the current fix
with ◉ and places with •. Press d or start with `~/tim/tim -local-map` to
jump to a 10 km view. Local widths are 60, 25, 10, 5, 2, 1 and 0.5 km.
The five regional widths range from 180 to 3,600 km. Press 0 to reset to
900 km. Scale assumes 1:2 terminal cells. TIM hides the map after
five seconds without a fresh position. Only explicit `-map`, `-local-map`, `-stats` or `-position`
requests include coordinates in a snapshot.

### Panning the map

On Map, use Vim keys `h` (left), `j` (down), `k` (up) and `l` (right).
Hold a key to keep moving. Each step covers 1/16 of the selected map width.
The crosshair (┼) and header coordinates mark the center. Zooming keeps
that point fixed. The GPS marker (◉) tracks the receiver while in view.
Press `g` or Home to follow GPS again at the current zoom, or `0` to
return to the 900 km view centered on GPS. Use uppercase `L` for the clock.

### Terminal map rendering

The map uses up to 240 columns. Widen the terminal for finer detail.
Press `n` to hide or restore names while keeping the GPS marker. A scale
bar appears when the header has room. At widths of 2 km or less, TIM can
label streets from the OpenMapTiles transportation_name layer. Surface
rail lines appear in violet where the tiles include them.

- **Text** uses Unicode quadrant blocks for coastlines and terrain edges,
  plus Braille dots for roads, railways and streams. For a truecolor terminal
  over SSH, try `tim --local-map --color=truecolor`.
- **Graphics** sends a PNG under the labels using the
  [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/).
  Each cell covers 6 × 12 image pixels. TIM selects this automatically for
  `TERM=xterm-kitty` or `xterm-ghostty` outside tmux and screen. When SSH
  changes TERM, use `tim --local-map --graphics=kitty` in a compatible
  terminal. If only names appear, use `--graphics=text`.
- Snapshots, `--color=none` and maps taller than 160 map rows use text.
  Both renderers use the same map data and work with `--offline`.

![Westminster Bridge and Waterloo station in the 1 km graphics layer](docs/map-london.png)

London at 1 km across, before TIM adds terminal labels and the GPS marker.
[OpenFreeMap](https://openfreemap.org/) · © [OpenMapTiles](https://openmaptiles.org/) ·
© [OpenStreetMap contributors](https://www.openstreetmap.org/copyright).

### Automatic maps and privacy

Local zoom levels (0.5–60 km) use [OpenFreeMap](https://openfreemap.org/),
© [OpenMapTiles](https://openmaptiles.org/) and
© [OpenStreetMap contributors](https://www.openstreetmap.org/copyright).
TIM requests only visible vector tiles when the map is open with a fresh
GPS fix, or for a local map snapshot. Panning, changes in location or zoom update
the requested tiles. Regional views (180–3,600 km) always use the bundled
atlas. No registration or API key is needed.

Tile requests reveal the approximate area and zoom to the provider. Tile
filenames can also reveal past locations. TIM does not send the GPS report.
Use `~/tim/tim -offline -local-map` to disable external map requests while
keeping local GPSD and Chrony access. With no matching cached tiles, TIM
automatically uses embedded data. Outside local coverage it shows a 180 km
overview until detail becomes available. The header shows the actual width
and data source (Online, Cache, Stale cache or Built-in).

The default cache is `~/.cache/tim/maps/` or `$XDG_CACHE_HOME/tim/maps/`.
Tiles are reused across restarts for seven days. TIM tries to refresh older
tiles and can use them when offline. Failed loads retry after a minute.
The default payload budget is 64 MiB. Override it per launch with
`~/tim/tim -cache-mb 128`. TIM removes the oldest downloaded tiles first.
Only files matching its own tile naming scheme are eligible for eviction.

### Embedded maps

The binary embeds land and city data derived from Natural Earth 1:10m
countries and populated places. The generated
files in `maps/` are included for normal Go builds. To regenerate them, run
`python3 maps/build.py /usr/share/satdump/resources/maps` on a machine with
the source shapefile and GeoJSON from SatDump.

Embedded local coverage is limited to the area around the station in Eastern Norway.
Major roads are red or orange, secondary roads yellow and minor roads grey.
Rivers are cyan, water blue and forest dark green. ▲ marks a peak. The closest levels show selected residential roads and
approximate building footprints. Map symbols and labels are generalized for
terminal resolution. Outside coverage, press 0 to return to the world map.

Local data © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright).
The derived regional data in `maps/detail.gz` is available under the
[Open Database License 1.0](https://opendatacommons.org/licenses/odbl/1-0/).
To regenerate it, download the [Geofabrik Østlandet GeoPackage](https://download.geofabrik.de/europe/norway/ostlandet/),
unzip it and run `python3 maps/detail.py /path/to/ostlandet.gpkg` with
Shapely 2 and Pycairo. Only rebuilding the data needs those dependencies.
The data includes local coverage bounds, so keep that in mind before sharing
the binary or source tree.

### Color themes

Press `t` or `T` to switch themes. The title bar shows
the active theme. TIM saves each selection in `~/.config/tim/theme` (or
`$XDG_CONFIG_HOME/tim/theme`) and restores it at startup. Use `tim --theme aurora`
to override the saved theme for one session. Pressing `t` or `T` saves the new
selection even when starting with an override.

| Theme | Appearance |
| --- | --- |
| `classic` | Original cyan and blue on the terminal background (default) |
| `amber` | Gold and copper on warm black |
| `aurora` | Mint and ice blue on deep teal |
| `dusk` | Lavender and rose on dark purple |

Terrain colors and plain-text
snapshots stay consistent across themes.

TIM checks TERM, COLORTERM and NO_COLOR. Use `-color truecolor`,
`-color 256`, `-color 16` or `-color none` to override automatic detection.
If the local terminal supports truecolor but SSH only forwards TERM, use
`ssh -t user@host '~/tim/tim -map -color truecolor'`.
Plain-text snapshots use monochrome output.

## Position

Press 4 or start with `~/tim/tim -position`. Coordinates are omitted from
ordinary snapshots. Use `~/tim/tim -once -position` to include them.

GPSD supplies WGS84 latitude and longitude in decimal degrees. TIM also
displays degrees, minutes and seconds. Mean sea level and ellipsoid heights
use GPSD’s separate altMSL and altHAE fields. Geoid separation is the value
reported by GPSD. ECEF gives Earth-centered, Earth-fixed coordinates in meters.
A dash means the measurement is unavailable. A 2D fix hides altitude and
ECEF data. Position expires five seconds after the last fix report.

The two-row height graph shows deviations from the mean sea level height averaged
over the visible samples, up to 120 fixes. Standard deviation and peak-to-peak
range describe the same window. Estimated errors come from GPSD. Even a
stationary receiver can report changing positions, speed and track.

## Signals

TIM reads two local GPSD streams on 127.0.0.1 port 2947. The JSON stream
provides fixes, satellite observations and pulse timestamps. The raw stream
provides u-blox UBX-NAV-PVT and single-block UBX-MON-RF messages. TIM checks
the packet checksum before displaying a reading. No root access, web service
or direct serial access is required.

Overview shows the GPS−UTC offset in seconds and the receiver's estimate
of time accuracy (tAcc) in nanoseconds. TIM requires valid, fully resolved
UTC in NAV-PVT. Signals also shows how far light travels in that interval.
The estimate describes the receiver and cannot establish system clock accuracy.

Signals shows the signed GPSD TOFF value in milliseconds (system timestamp
minus serial reference time). Both receiver latency and system clock error
contribute to this value. TIM keeps it separate from PPS statistics.
TOFF and tAcc expire after five seconds. The Health column shows the GPSD
satellite health flag as OK, Bad or — (unknown). A healthy satellite may
still be unused. Position shows magnetic variation in degrees when available.

The receiver normally reports RF data every ten seconds. TIM hides readings
after 25 seconds. Jamming status comes from the receiver. The 0–255 indicator
is a raw value, not a probability. Interference alone cannot establish intent.
Noise per millisecond and automatic gain control (AGC) are receiver counts.

By default the satellite list puts satellites used in the fix first, marked with an
asterisk. Constellation counts show used / seen. SV identifies the satellite.
Elevation and azimuth are in degrees. The signal bar reaches full width at
50 dB-Hz. PDOP and GDOP describe satellite geometry.

PPS offset is the system timestamp minus the GPSD reference timestamp at the
pulse. A positive value means the system clock is ahead. The graph scales
symmetrically around zero using the largest visible absolute offset.
The PPS and height graphs use two rows with zero at the seam. Read the
top edge of each bar from left to right. A dot marks the lowest level.
Each column represents one sample, with the newest on the right.
Mean, population standard deviation and peak-to-peak range use up to 120
recent offsets in memory. After a three-second gap TIM hides these statistics
and starts a new sample window with the next pulse.

## Time sources

The clock shows system time. TAI − UTC comes from the Linux kernel.
TIM reads `chronyc -c -n tracking` every two seconds and `chronyc -n sources`
every eight seconds. Positive NTP − system means the system clock is behind.

Every five seconds TIM reads service status and the journal for
`ptp4l-gm` and `phc2sys-gm`. The port role comes from the latest transition
for port 1 in the last 50 messages of the current boot. An active status
alone means the role is unknown. PHC statistics compare eth0 with the system
clock and expire after 25 seconds at the next poll. The user needs journal
read access for these details. TIM makes no clock adjustments.

On Overview, `Light ≈` shows how far light travels in vacuum during the
PHC clock read delay or the absolute PPS offset. For example, 993 ns
corresponds to about 298 m. This is a scale comparison only. It gives
neither the network cable length nor the GPS position error.

## Standalone operation

Only the Linux executable is needed at runtime. Copy it to a machine with
the matching CPU architecture and run it from any directory. No Go toolchain,
ChronoGPS web service, database, prior samples or TIM background service is
required. The overview works without internet access.

- GPSD on localhost provides the available GNSS data. PPS and RF details
  depend on which messages the receiver and GPSD provide.
- Chrony data requires a running chronyd and the chronyc command on PATH.
- PTP details are optional and use the systemd units described above.

TIM retries unavailable sources while running. Live graphs start empty each session. The Statistics tab restores local
summaries. The optional tile cache contains only map data.

## Build

On Linux with Go 1.19 or newer, run `go test ./...` and `CGO_ENABLED=0 go build -trimpath -o tim .`.
To cross-compile for the Pi from another Linux machine, run
`CGO_ENABLED=0 GOARCH=arm64 go build -buildvcs=false -o tim .`.
