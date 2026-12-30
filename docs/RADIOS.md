# Radios and station hardware

What has been tried with OpenLog on real equipment, and what the program
can't do with some of it. A radio missing from the tables is untested, not
unsupported: the radio settings list every model OpenLog has commands for.

- [Tested radios](#tested-radios)
- [What each radio family can do](#what-each-radio-family-can-do)
- [Other hardware](#other-hardware)
- [Not supported](#not-supported)
- [Adding a test result](#adding-a-test-result)

In the test tables:

| Mark | Meaning |
|---|---|
| ✅ | works on the real device |
| ❌ | tried, does not work |
| ? | not tested yet |
| – | OpenLog can't do this with the device |

## Tested radios

| Radio | Read frequency | Set frequency | Read mode | Set mode | Send CW (CAT) | CW speed and stop (CAT) | PTT (CAT) | Read split |
|---|---|---|---|---|---|---|---|---|
| Icom IC-7600 | ✅ | ✅ | ✅ | ✅ | – | - | ? | ? |
| Icom IC-9700 | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ? |
| Yaesu FTDX5000 | ✅ | ✅ | ✅ | ✅ | - | – | ? | ? |

- **Icom IC-7600 on Windows** (over its USB port): versions before
  2.5.0-alpha2 never see it answer. Fixed in 2.5.0-alpha2.

## What each radio family can do

What OpenLog has commands for, from the program itself and not from tests.
A single radio may lack some of them.

| Family | Frequency and mode | VFO B | Read split | PTT (CAT) | Send CW (CAT) | CW speed and stop (CAT) | SO2V: VFO heard and VFO transmitting |
|---|---|---|---|---|---|---|---|
| Icom CI-V | yes | if the radio answers | if the radio answers | yes | yes | yes | yes, stereo is dual watch |
| Yaesu, modern (FT-450D, FT-710, FT-891, FT-950, FT-991, FT-2000, FTDX series, FTX-1) | yes | yes | yes | yes | yes | no | yes, no stereo |
| Yaesu, older (FT-100D, FT-8x7, FT-818, FT-900, FT-920, FT-990, FT-1000 series) | yes | no | no | yes | no | no | no |
| Kenwood, Elecraft, FlexRadio, Expert, ELAD, Thetis, QRP Labs, LAB599, RGO One, TenTec, Xiegu | yes | yes | yes | yes | yes | no | yes, stereo is the sub receiver on the Elecraft K3 and K4 |
| TCI (Expert, Thetis, AetherSDR) | yes | yes | yes | yes | yes | no | yes, VFO B through the second receive channel |

- **CW speed and stop:** where it says "no", set the speed on the radio.
  Esc doesn't stop a message the radio has already received.
- **CW through CAT** goes out on the radio that transmits.
- **SO2V:** the focused entry line's VFO is the one heard, and the
  message's VFO transmits: `FR`/`FT` on Kenwood, `VS`/`FT` on Yaesu,
  VFO A/B select and split on Icom. Stereo also listens to the other VFO
  where the radio can. An Icom radio doesn't say which VFO is selected,
  so select them from OpenLog, not on the radio. Older Yaesu radios stay
  on VFO A and transmit on B through split.
- **A radio receiving on VFO B** (in SO1R or SO2R) gives the entry line
  VFO B's frequency.
- **Older Yaesu radios** need a WinKeyer or serial keying for CW. All of
  them are sent the FT-817/857/897 commands, so the others in that row are
  the least certain to work.
- **PTT through CAT** is used by the voice keyer.
- **Data mode for the voice keyer** (Settings → CW and voice): Icom
  radios switch to USB-D or LSB-D and modern Yaesu radios to DATA-U or
  DATA-L while a message plays, then back. The Kenwood row is sent
  Kenwood's `DA` command, which not every radio in it has. Older Yaesu
  and TCI radios don't switch.
- **Split** is only read, except in SO2V, where OpenLog switches it to
  transmit on the other VFO.
- **Yaesu, modern:** the default is 4800 baud with RTS on, as the radios
  leave the factory. If the radio's CAT rate was changed, set the same
  rate under the radio's connection details.
- **Icom:** the default is the model's factory CI-V address. If it was
  changed in the radio, enter it under the connection details, in hex as
  the radio shows it (`7A`).

## Other hardware

| Type | Supported | Tested with | Result |
|---|---|---|---|
| CW keyer | WinKeyer v2/v3 | – | ? |
| CW keying by serial port | DTR or RTS, PTT on the other line | – | ? |
| SO2R controller | OTRSP devices: transmit and receive switching, see below | – | ? |
| Rotator | PstRotator (UDP) | – | ? |
| Rotator | Yaesu GS-232 and compatible controllers | – | ? |
| Antenna switching | setting only, see below | – | – |
| Voice keyer | the computer's sound output | – | ? |
| Contest recorder | sound inputs, through ffmpeg | – | ? |

- **SO2R:** the controller switches the transmitter to the radio of the
  message going out, and the receive audio (one radio or stereo). Each
  radio's band goes to the band outputs (`AUX`) in BCD band data, 1 for
  160 m up to 10 for 6 m; other bands are 0.
- **SO2R without a controller:** both radios have entry lines, and only
  one transmits at a time. CW through CAT and the voice keyer go to the
  radio that transmits; a WinKeyer or serial keyer keys whichever radio
  it is wired to.
- **Antenna switching:** the antenna server address can be set, but
  OpenLog doesn't connect to it yet.

## Not supported

OmniRig, LPT ports, microHAM / EZMaster / MOAS SO2R, EA4TX rotators and
TCI audio. The full list is in [FEATURES.md](FEATURES.md#not-yet).

## Adding a test result

Open an issue or a pull request with:

- the device, and its firmware version if you know it;
- the OpenLog version (Help → About) and operating system;
- how it is connected: USB, serial or network, and the baud rate;
- which columns of the table you tried, and what happened in each.

Only mark what was tried on the real device. Describe anything marked ❌
in a line under the table.
