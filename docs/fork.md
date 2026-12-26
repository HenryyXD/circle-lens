# What this fork changes

This is a fork of [Circle Lens](https://github.com/fauzulkc/circle-lens) by [Fauzul Chowdhury](https://fauzul.com/circle-lens), who made the app, its name and its icon. I use it to read small text on Windows 10, and I changed the Windows app to suit that. This page lists what is different. If you want the original, get it from [its own repository](https://github.com/fauzulkc/circle-lens).

## At a glance

The original here is version 1.2.3, which this fork is built from.

| | Original | This fork |
|---|---|---|
| **Windows 10** (version 2004 and later) | a still picture, taken as the lens opens | live, as on Windows 11 |
| **Shape** | circle | rectangle or circle; it starts as a rectangle |
| **Resize while it's open** | no | <kbd>Alt</kbd> + <kbd>Shift</kbd> + arrow keys (rectangle only) |
| **Zoom, open and close with the mouse alone** | no | hold mouse 5 and turn the wheel, or left-click |
| **Enlarged text** | smoothed, so a little soft | sharper edges, with three levels of sharpness |
| **At the edge of a monitor** | you see the edge once the pointer is on it | you see the edge before the pointer gets there |
| **Zoom out when moving fast** | on | off (you can turn it on) |
| **Automatic updates** | on | off, because an update would install the original |

The browser extension and the website script are the same as the original's.

## The rectangle

A line of text leaves a circle at both sides after a few words. The rectangle keeps more of the line in view.

![The same page under the circle and under the rectangle. The rectangle shows most of each line](media/fork-shapes.png)

- **Choose the shape:** right-click the tray icon, then **Lens shape**. It's in the settings panel too.
- **Choose a size:** Small (1000 × 250), Medium (1400 × 350, the default), Large (1800 × 450) or Extra large (2200 × 600).
- **Or resize it while it's open:** <kbd>Alt</kbd> + <kbd>Shift</kbd> + <kbd>←</kbd> <kbd>→</kbd> changes the width, and <kbd>↑</kbd> <kbd>↓</kbd> the height. It remembers the size. If you already use one of those combinations for something else in Circle Lens, yours wins.
- It stays centred on the pointer, and is never larger than the monitor.
- It has no convex rim, so lines of text stay straight up to the edge.

## With the mouse alone

Hold the mouse's forward side button (mouse 5):

- **and turn the wheel** to zoom in or out. Turning it up also opens the lens if it's closed.
- **and left-click** to open or close the lens.

The other apps get none of that: no scroll, no click, no Forward. Press and release the button on its own and it still goes Forward, only on the release instead of the press. If you hold it for 10 seconds without using it, the lens lets go: release it and press again.

While this is on, an app that needs the button held down (a game, push-to-talk) doesn't see it. To use mouse 4 (Back) instead, or to turn it off, right-click the tray icon, then **Mouse side button**, or open the settings panel. Over a program running as administrator, Windows keeps the mouse from the lens, so the button does what it always did.

## Sharper text

The lens enlarges what is already on the screen, so it can't add detail. The original's smoothing also softens the edges of the letters. This fork enlarges each capture with a sharper filter (Lanczos), sharpens it, and moves the result by whole pixels so the letters don't shimmer. No colour goes beyond those of the nearest original pixels, so the letters get no light or dark outline.

Right-click the tray icon, then **Sharpness**, or open the settings panel: **Off**, **Soft** (the default) or **Strong**.

![The same words at 1.5× zoom, shown four times larger: soft with the original's filter, sharper with this fork's](media/fork-sharpness.png)

On Windows the graphics card does this (Direct3D 11), and the processor does if the card can't. It happens once for each capture, on its own thread, so frames don't wait for it. There is no AI, and nothing leaves the computer.

The code is in [magnify.go](../desktop/internal/render/magnify.go) and [graphics_windows.go](../desktop/cmd/circle-lens/graphics_windows.go).

## At the edges of the screen

The pointer is always in the middle of the lens. Near an edge, part of the lens goes off the screen, and the picture runs ahead of the pointer: when the lens touches the edge, it already shows the screen right up to it. A lens wider than half the monitor shows it once the pointer is within a quarter of the monitor from the edge. The same goes for the height.

This means that near an edge, the middle of the lens shows a point a little further towards the edge than where the pointer is. A click lands where the pointer is. Right at the edge, and away from the edges, the two are the same.

The lens doesn't continue on the next monitor.

The code is in [place.go](../desktop/internal/lens/place.go).

## Smoother movement

The lens now draws in step with the monitor the pointer is on. On a 155 Hz monitor with Windows 10, moving at three speeds, an earlier build of this fork drew 122 to 152 frames a second, and this one draws 154. There can still be a short hitch now and then.

## Windows 10

Windows 10 refuses to leave the original's kind of window out of screen captures, so the lens would magnify itself. This fork draws the lens in a kind of window that Windows 10 does leave out. That window stays still while the lens moves inside it, so the lens doesn't shake.

This is the one part I've offered to the original, in [pull request #9](https://github.com/fauzulkc/circle-lens/pull/9). The rest is my own preference and isn't part of that pull request.

## Before you install it

- **There is no download here.** The download links in the README are the original app.
- **It replaces the original.** It has the same name, icon, install folder and settings file, so you can't have both installed. It also shows the same version number, 1.2.3.
- **I use it on one Windows 10 PC.** I haven't tried this version on Windows 11 or macOS.

To build it, you need Node 22 and Go 1.22 or later:

```bash
npm install
npm run build
```

Then open `desktop/dist/CircleLens-Setup-1.2.3.exe`. To go back, install the [original](https://github.com/fauzulkc/circle-lens/releases/latest).

## License

MIT, like the original. See [LICENSE](../LICENSE).
