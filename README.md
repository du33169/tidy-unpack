<p align="center">
  <img src="assets/logo/png/tidy-unpack-256.png" width="120" height="120" alt="Tidy Unpack logo">
</p>

<h1 align="center">Tidy Unpack</h1>

<p align="center">
  <strong>Unpack the files. Skip the mess.</strong>
</p>

<p align="center">
  A small, open-source Windows utility that adds smart extraction to 7-Zip.
</p>

<p align="center">
  <a href="../../releases/latest"><img src="https://img.shields.io/github/v/release/du33169/tidy-unpack?style=flat-square" alt="Latest release"></a>
  <a href="../../actions/workflows/check.yml"><img src="https://img.shields.io/github/actions/workflow/status/du33169/tidy-unpack/check.yml?style=flat-square" alt="CI status"></a>
  <a href="../../releases"><img src="https://img.shields.io/github/downloads/du33169/tidy-unpack/total?style=flat-square" alt="Downloads"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/du33169/tidy-unpack?style=flat-square" alt="License"></a>
  <img src="https://img.shields.io/badge/platform-Windows-0078D4?style=flat-square&logo=windows11&logoColor=white" alt="Platform">
</p>

<p align="center">
  <a href="../../releases/latest">Download</a> ·
  <a href="#features">Features</a> ·
  <a href="#installation">Installation</a> ·
  <a href="#usage">Usage</a> ·
  <a href="development.md">Development</a>
</p>

## Why Tidy Unpack?

[7-Zip](https://www.7-zip.org/) is great, but it has lacked smart extraction for decades.

**Extract Here** floods your folder with files? **Extract to folder** leaves the output annoyingly nested?

Now, Tidy Unpack skips the mess for you in one click.

- `report.zip {report.pdf}`                      -> `report.pdf`
- `photos.zip {A.png, B.png, C.png}`   -> `photos/{A.png, B.png, C.png}`
- `proj.zip {proj/{doc.md, hello.c}}` -> `proj/{doc.md, hello.c}`

## Features

- **Smart extraction**: automatically pick the tidiest unpack structure based on the archive contents. You can customize the rules too.
- **Right-click menu**: extract the way you always have.
- **Preview and extract**: need more control? Preview the file structure after extraction and choose a strategy.
- **Continuous extraction**: also extract the single archive nested inside another one, like tar.gz.
- **Clean up**: move the original archive (and all its volumes) to the Recycle Bin.
- **Password book**: save frequently used archive passwords to auto-try, instead of typing them again and again.
- **Fast and lightweight**: single small binary, no Electron, no webview.

## Screenshots

<table>
  <tr>
    <th>Right-click menu</th>
    <th>Main window</th>
    <th>Preview and extract</th>
  </tr>
  <tr>
    <td><img src="assets/screenshots/context-menu.png" width="1030" alt="Explorer context menu of an archive with Smart extract and Preview and extract"></td>
    <td><img src="assets/screenshots/main-extract.png" width="636" alt="Main window: drop archives to extract"></td>
    <td><img src="assets/screenshots/preview-extract.png" width="591" alt="Preview and extract: choose how the archive is unpacked"></td>
  </tr>
</table>

## Installation

1. Install [7-Zip](https://www.7-zip.org/).
2. [Download the latest release](../../releases/latest) and install.
3. Launch Tidy Unpack and follow the instructions.

## Usage

### Right-click menu

Right-click an archive and choose **Smart extract** to use your rules, or **Preview and extract…** to review the layout first. On Windows 11, look under **Show more options**.

### From the app

Open Tidy Unpack, then drag and drop an archive onto it to extract. You can also tweak the extraction rules and settings.

### Command line

```bash
/path/to/tidy-unpack.exe [ARCHIVE]
```

Run `tidy-unpack.exe --help` for more information.

## Development

See [development.md](development.md).

## License

Tidy Unpack is licensed under the [GNU General Public License v3.0](LICENSE)
