# Haze Weather Radio

Haze Weather Radio builds weather, forecast, and alert audio feeds from ECCC, NWS, and other configured sources. It includes web control, TTS, routine playout, CAP alert ingest, IVR, Icecast, and local or network audio outputs.

## Safety

Haze can generate valid SAME headers and attention tones. Only use RF or alert output where you are authorized to do so. Do not interfere with official alerting or broadcast services.

See [Account Sign-In Operations](docs/accounts-security.md) before enabling account mode on a live operator panel.

## Build

The build scripts create a portable bundle in `dist/` containing Haze, its managed services, web files, and default configuration.

### Windows

Install Git, Rust stable, Go 1.25, FFmpeg, CMake, Ninja, and the GStreamer development runtime. From PowerShell:

```powershell
git clone https://github.com/meowraii/haze-weather-radio.git
cd haze-weather-radio
.\scripts\build-haze.ps1
```

### Linux

Install the native dependencies for your platform.

#### Debian or Ubuntu

```bash
sudo apt update
sudo apt install -y \
  build-essential clang cmake pkg-config git curl \
  ffmpeg openssl redis-server libasound2-dev libopus-dev libopusfile-dev libssl-dev libudev-dev \
  libgstreamer1.0-dev libgstreamer-plugins-base1.0-dev \
  gstreamer1.0-tools gstreamer1.0-libav \
  gstreamer1.0-plugins-base gstreamer1.0-plugins-good \
  gstreamer1.0-plugins-bad gstreamer1.0-plugins-ugly
```

#### Fedora, Rocky Linux, or other DNF systems

```bash
sudo dnf install -y \
  gcc gcc-c++ clang cmake pkgconf-pkg-config git curl \
  ffmpeg-free ffmpeg-free-devel alsa-lib-devel openssl openssl-devel redis systemd-devel \
  opus-devel opusfile-devel gstreamer1-devel gstreamer1-plugins-base-devel \
  gstreamer1-plugins-base gstreamer1-plugins-good \
  gstreamer1-plugins-bad-free gstreamer1-plugins-ugly gstreamer1-libav
```

Fedora's `ffmpeg-free` build has restricted codec support. Enable RPM Fusion and install its `ffmpeg` packages if your required media format is unavailable. Rocky Linux may require EPEL and a multimedia repository for the equivalent FFmpeg and GStreamer plugin packages.

#### Arch Linux

```bash
sudo pacman -S --needed \
  base-devel clang cmake pkgconf git curl ffmpeg openssl redis systemd alsa-lib \
  opus opusfile gstreamer gst-plugins-base gst-plugins-good \
  gst-plugins-bad gst-plugins-ugly gst-libav
```

#### FreeBSD

```sh
sudo pkg install -y \
  bash git curl cmake pkgconf llvm gmake ffmpeg openssl redis alsa-lib opus opusfile \
  gstreamer1 gstreamer1-plugins-all
```

FreeBSD builds use the same `scripts/build-haze.sh` command. The portable bundle name is automatically tagged `FreeBSD`.

Install Rust stable and Go 1.25 or newer. The standard Rust installer works on Linux and FreeBSD:

```bash
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal
source "$HOME/.cargo/env"
```

Install Go using your distribution or [go.dev](https://go.dev/dl/), then ensure `go version` reports 1.25 or newer.

Build the bundle:

```bash
git clone https://github.com/meowraii/haze-weather-radio.git
cd haze-weather-radio
bash scripts/build-haze.sh
```

## Run

Copy the completed portable bundle to its runtime machine. Keep its `managed`, `audio`, and `webroot` directories beside the Haze executable.

```bash
./haze --config config.yaml --workdir /path/to/haze-runtime
```

On Windows:

```powershell
.\haze.exe --config config.yaml --workdir C:\path\to\haze-runtime
```

Use `config.yaml` for service settings. Feed, output, voice, and product wording belong in `managed/configs/`. Use the scripts in `scripts/` for packaging and service installation.

### Desktop tray

Interactive Haze launches on Windows and Linux register a desktop tray icon. Left-clicking the icon opens the public panel in the default browser. Its context menu provides `Open Public Panel`, `Restart All Services`, and `Exit`.

`Restart All Services` restarts every enabled managed Go and Rust service while leaving the Haze host, event bridges, and tray running. `Exit` uses the normal graceful shutdown path. The public panel address uses `HAZE_PUBLIC_BASE_URL`, `WEB_BASE_URL`, or `WEB_HOSTNAME` when configured, then falls back to the public web-panel listener in `config.yaml`. Wildcard listeners such as `0.0.0.0` open through loopback.

Windows Service Control Manager launches do not create a tray because Windows services run outside the interactive desktop session. On Linux, the tray requires a graphical session, a D-Bus session bus, and a desktop StatusNotifier host. Headless and system-service launches continue normally without a tray.

### Local Windows development server

This workstation uses `dist/Haze-RadioMET-Development` as its persistent, isolated development runtime. The public and admin panels are available only on [http://127.0.0.1:18080](http://127.0.0.1:18080). Runtime state, generated audio, logs, and the local catalog overlay stay inside that directory.

The development profile deliberately combines these configurations:

| Concern | Development source |
| --- | --- |
| Feed definitions | `managed/configs/cwxr-feeds.xml`, currently 11 CWRS feeds |
| Location feed bindings | `managed/configs/local-development-locations.xml` |
| TTS readers | RadioMET `managed/configs/readers.xml` |
| Product wording and personality | RadioMET `managed/configs/products.xml` and the `operator` settings in the local `config.yaml` |
| Outputs | `managed/configs/local-development-output.xml`, with feed WebRTC enabled and every other output type disabled |

The local `config.yaml` enables media and playout only to supply public WebRTC audio for the configured feeds. HTTP audio, Icecast, UDP, RTP, RTMP, SRT, RTSP, audio-device output, CGEN, EAS NET, webhooks, ASR, IVR, and the receiver endpoint remain disabled. CAP ingest, weather data ingest, product rendering, RadioMET TTS, playlists, the location service, and the web panel remain enabled. The panel binds to loopback and authentication is disabled only for this local profile. Do not expose port `18080` beyond this machine.

The public `/feeds` and `/listen` pages remain available when a profile has no WebRTC or HTTP output. In that state they show feed and served-location information without rendering audio players.

Start the existing development server from the repository root:

```powershell
.\scripts\start-local-development.ps1
```

Stop only that isolated instance:

```powershell
.\scripts\stop-local-development.ps1
```

Both scripts verify the executable path before acting on a PID. The stop script only terminates managed Haze processes whose executable paths remain inside the isolated development directory.

### Public coverage-map basemap

The public feed coverage map reads its basemap profile from `managed/maps/public-basemap.json`. The bundled profile points MapLibre GL JS at the OpenFreeMap dark vector style and an optional Esri World Imagery raster layer. The corner control switches between vector and satellite rendering, and both providers are fetched directly by the browser.

If the profile is missing, invalid, or the detailed style cannot be reached, the map falls back to a local dark coverage-only background. Served areas and alert polygons continue to render. The public endpoint validates the exact bundled HTTPS vector and satellite endpoints, and the public content-security policy allows map resources only from those hosts.

The default profile is intentionally small. It follows the upstream detailed style as it evolves instead of copying a large generated style bundle into each Haze portable runtime. Changing providers requires updating the managed profile and the server-side provider allowlist together.

Before refreshing binaries, stop the server. Rebuild the Go services and current MSVC Rust services, then copy the Rust executables into the same runtime:

```powershell
.\scripts\build-go-services.ps1 -OutputDir dist/Haze-RadioMET-Development
$Clang64Bin = "C:\msys64\clang64\bin"
$env:Path = "$Clang64Bin;C:\msys64\usr\bin;$env:Path"
$env:PKG_CONFIG = "$Clang64Bin\pkg-config.exe"
$env:PKG_CONFIG_PATH = "C:\msys64\clang64\lib\pkgconfig;C:\msys64\clang64\share\pkgconfig"
Remove-Item Env:PKG_CONFIG_LIBDIR -ErrorAction SilentlyContinue
cargo build -p haze -p haze-location -p haze-cap -p haze-playout
cargo build -p haze-media --features gstreamer-backend
Copy-Item .\target\debug\haze.exe .\dist\Haze-RadioMET-Development\haze.exe -Force
Copy-Item .\target\debug\haze-location.exe .\dist\Haze-RadioMET-Development\bin\haze-location.exe -Force
Copy-Item .\target\debug\haze-cap-ingest.exe .\dist\Haze-RadioMET-Development\bin\haze-cap-ingest.exe -Force
Copy-Item .\target\debug\haze-media.exe .\dist\Haze-RadioMET-Development\bin\haze-media.exe -Force
Copy-Item .\target\debug\haze-playout-rs.exe .\dist\Haze-RadioMET-Development\bin\haze-playout-rs.exe -Force
```

The Go build refreshes `managed`, `audio`, and `webroot` from the bundle while preserving the local root `config.yaml` and runtime state. The start script adds the installed MSYS2 CLANG64 GStreamer runtime to the isolated process environment so the MSVC media executable can provide WebRTC encoding. Verify the server with:

```powershell
Invoke-RestMethod http://127.0.0.1:18080/api/public/v1/health
Invoke-RestMethod http://127.0.0.1:18080/api/public/v1/panel/state
Invoke-RestMethod 'http://127.0.0.1:18080/api/public/v1/feed/map?feed=cwxr-sk01'
```

### IVR location lookup

Callers reach one `location_lookup` menu that accepts any kind of location at once. They can say a city, town, postal code, station ID or location code, or type a location code, a province or state number, or a name spelled with T9 or multitap, then press pound. A province number or a spoken province narrows the next attempt to that region, and 0 plays the NOAA Geophysical Alert Message. Spoken codes are understood in English, French and Spanish, including number words ("three oh six", "soixante-dix-sept"), letters and the NATO alphabet. The menu lines live in `managed/configs/ivr.xml`. Older files without the menu use built-in English and French defaults.

### Offline IVR speech recognition

Voice lookup runs speech recognition on the Haze host with [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx) and NVIDIA's open Parakeet TDT 0.6B v3 model, which covers English, French and Spanish in one model. `haze-asr` decodes in process through the native binding Kokoro TTS already ships, so there is no sidecar to start and no hosted transcription fallback.

Portable bundles exclude the model (about 650 MB). Install it once in the runtime directory:

```bash
sh managed/scripts/install-asr-model.sh
```

On Windows:

```powershell
.\managed\scripts\install-asr-model.ps1
```

The installer extracts `runtime/models/asr/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8` atomically and prints the archive's SHA-256 digest. Set `HAZE_ASR_MODEL_SHA256` to pin it on later installs. Restart Haze after installing or replacing the model. If the model is unavailable, voice lookup is disabled while typed codes, T9 and multitap entry keep working.

FreeBSD builds have no sherpa-onnx binding. There, set `services.go.asr.provider: local_whisper` to use the checksum-pinned Whisper `base-q5_1` model through the bundled `whisper-server`, installed with `managed/scripts/install-whisper-model.sh`.

### IVR telephone location-code API

The IVR exposes its current Hello Weather telephone-code directory on its configured HTTP listener. The listener defaults to loopback and should remain private unless it is placed behind an appropriate HTTPS reverse proxy.

```text
GET /ivr/v1/location-codes
GET /ivr/v1/location-codes?province=SK
GET /ivr/v1/location-codes?q=saskatoon&limit=25&offset=0
```

Results are sorted by the five-digit canonical code and include the shorter `dial_code`, province-local `regional_id`, English `name`, French `name_fr`, province, forecast target, and numeric `latitude` and `longitude` from the source-qualified ECCC city-page point. When no distinct French catalog name is available, `name_fr` falls back to the English name. Where a unique, exact match to a Statistics Canada census subdivision exists, `population` and `census_year` contain its official census value and reference year. They are omitted for ambiguous or non-municipal locations. Where an exact catalog city-and-province match exists, `postal_codes` contains sorted three-character Canadian forward sortation area prefixes and `postal_code_format` is `fsa`. This bounded list contains at most 64 entries, with `postal_codes_truncated` set when more are available. Exact six-character postal codes identify delivery areas and are not assigned to an entire weather location. `feed_id`, language, and timezone are included only when a configured feed directly covers the location. With no `limit`, the complete directory is returned. An explicitly supplied `limit` is capped at 500 and can be combined with `offset` for pagination. The optional `source` parameter currently accepts only `hello_weather`. The `q` filter also matches returned FSA prefixes.

### IVR point API

The read-only point service resolves coordinates, names, and provider identifiers through the event-brokered Haze location service. `/point` and `/ivr/v1/point` are equivalent.

```text
GET /point?geocode=52.13%2C-106.67
GET /point?icao=CYXE
GET /point?iata=YXE
GET /point?citypage=sk-40
GET /point?helloweather=06040
GET /point?postal=S7L%202V7
GET /point?name=Saskatoon
GET /point?scheme=hydrometric&authority=eccc&value=05HG001
```

Each request accepts exactly one selector. Convenience selectors cover `geocode`, `name`, `icao`, `iata`, `citypage`, `helloweather`, `postal`, and canonical `id`. Any other catalog identifier can be queried with `scheme` and `value`, plus optional `authority` for source-qualified resolution. Optional `country`, `region`, `locale`, and `limit` controls narrow the query. Limits are capped at 10 because name and reverse-geocode queries may be ambiguous.

Responses contain bounded canonical candidates with localized names, every identifier attached to each returned entity, capabilities, point coordinates, match confidence, and ambiguity metadata. `population` and `census_year` are included only for a verified Statistics Canada census subdivision or a uniquely bridged ECCC forecast location. Stations, zones, and other nearby results never inherit a municipality's population. Attributes, deployments, evidence blobs, bounding boxes, and area geometry are not exposed. A six-character Canadian postal code falls back to its three-character FSA when the exact delivery-area record is unavailable. Hello Weather codes resolve through their linked ECCC city-page point.

### VoIP.ms DID line selection

Route each VoIP.ms DID to `sip:{DID}@sip.teleweather.ca:5080` so Haze receives the called number as the SIP user. Haze preserves the calling party identity and uses the called DID to select the IVR line. Canadian geographic DIDs can select an enabled province or territory line by area code, while toll-free and otherwise unmatched DIDs use the Canada line.

For deterministic routing, add the normalized number to the line's `dids` list under `services.go.ivr.extensions`. `caller_id_name` sets the connected-line display name advertised toward the SIP provider. Both fields are optional, and an explicit DID mapping takes precedence over area-code inference.

```yaml
- extension: "haze"
  dids: ["+18005550123"]
  caller_id_name: "Canada TeleWeather"
  province: "CA"
```

Connected-line display is provider and destination dependent. It does not replace the inbound caller's `From` identity and does not guarantee that a PSTN handset will display the configured line name.

### Public WebRTC behind NAT

Set `services.rust.media.webrtc.public_ip` to the gateway's public IPv4 address and configure a bounded `udp_port_min` and `udp_port_max`. Forward that same UDP range one-to-one from the gateway to the Haze host and allow it through the host firewall. Each concurrent WebRTC listener uses one UDP port. Environment variables `HAZE_MEDIA_WEBRTC_HOST`, `HAZE_MEDIA_WEBRTC_UDP_PORT_MIN`, and `HAZE_MEDIA_WEBRTC_UDP_PORT_MAX` override these values for machine-specific deployments.

This static ICE path works for clients that can send outbound UDP. A TURN service with short-lived credentials is still required for networks that block WebRTC UDP completely. Do not publish a permanent TURN password in `config.yaml`, panel state, logs, or the web bundle.

### Account mode dependencies

Production account mode additionally requires:

- Redis running on a private or loopback interface for session leases, revocation, and atomic rate limits.
- Five private runtime variables: `HAZE_REDIS_URL`, `HAZE_PASETO_V4_LOCAL_KEY`, `HAZE_PASSWORD_PEPPER`, `HAZE_MFA_ENCRYPTION_KEY`, and `HAZE_AUDIT_HMAC_KEY`.
- HTTPS for the operator panel. Account cookies are always `Secure`, `HttpOnly`, and `SameSite=Strict`.
- Accurate system time for TOTP MFA.

Account mode fails closed if Redis or a required key is unavailable. Generate each cryptographic key independently, keep the live `.env` mode at `0600`, and never publish the environment file, account database, or audit keys through the web panel or Samba. See [Account Sign-In Operations](docs/accounts-security.md) for Redis setup, key generation, bootstrap administration, recovery, proxy trust, and audit-log guidance.

## Project layout

- `crates/`: Rust host, media, playout, ingest, and CGEN services.
- `services/go/`: web panel, TTS, product renderer, playlist, IVR, and webhooks.
- `bundle/`: portable runtime assets and operator-managed defaults.
- `scripts/`: build, packaging, and service helpers.

## LLM Assistance Disclaimer
Haze was programmed with the assistance of a Large Language Model (LLM). If you do not like this, then do not use the program... or do. Whatever you want, because I don't really care.
