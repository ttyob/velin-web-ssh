# JetBrains Git and diff UI attribution

This project's Git conflict workflow was informed by the public JetBrains
Git4Idea and diff UI architecture. No source files from those repositories
were copied into this implementation. The following upstream projects are
Apache License 2.0 and are credited for the concepts of a three-way conflict
model, per-conflict resolution, and a multiple-file merge workflow:

- <https://github.com/JetBrains/intellij-community/tree/master/plugins/git4idea>
- <https://github.com/JetBrains/intellij-community/tree/master/platform/diff-impl>
- <https://github.com/JetBrains/intellij-community/tree/master/platform/vcs-impl>

This project is independent software and is not affiliated with or endorsed
by JetBrains. If a future change incorporates Apache-2.0 code from those
repositories, retain the upstream copyright and license notice with the copied
source in addition to this attribution.

---

# IntelliJ file-type icon geometry

The file-list icon geometry, folded-file silhouette, folder silhouette and
16 by 16 color-band layout are based on the IntelliJ IDEA and PhpStorm
open-source icon system:

- <https://github.com/JetBrains/intellij-community/tree/master/platform/icons/src>

The upstream icon files carry this notice:

> Copyright 2000-2021 JetBrains s.r.o. Use of this source code is governed by
> the Apache 2.0 license that can be found in the LICENSE file.

They are available under the Apache License, Version 2.0:

- <https://www.apache.org/licenses/LICENSE-2.0>

Language-specific badges not present in that open-source directory use the
same 16 by 16 grid and file/folder geometry. Jeex Terminal is independent
software and is not affiliated with or endorsed by JetBrains.

---

# Termux terminal emulator and view

The Android client under mobile2/ embeds the terminal-emulator and
terminal-view libraries from Termux so the WebSSH terminal can reuse a
mature VT parser, scrollback buffer and text selection instead of a custom
implementation:

- <https://github.com/termux/termux-app>

Those two libraries descend from the Terminal Emulator for Android project
and are distributed under the Apache License, Version 2.0. Each library keeps
the upstream TERMUX_LICENSE.md; the surrounding Termux application code is
GPLv3 and is not used here.

- <https://www.apache.org/licenses/LICENSE-2.0>

---

# Bundled Android fonts

The Android client under mobile2/ bundles two fonts so terminal text and
symbols render consistently instead of depending on what each device ships:

- JetBrains Mono Regular, <https://github.com/JetBrains/JetBrainsMono>
- Noto Sans Symbols 2 Regular, <https://github.com/notofonts/noto-fonts>

Both families are distributed under the SIL Open Font License, Version 1.1.
The bundled files are unmodified copies of the upstream releases.

- <https://openfontlicense.org>

---

# Android code editor

The Android file editor uses the unmodified Sora Editor and language-textmate
0.23.6 Maven libraries, distributed under LGPL-2.1-or-later:

- <https://github.com/Rosemoe/sora-editor/tree/0.23.6>

Bundled TextMate grammars originate from VS Code 1.95.3 and Sora's Kotlin
sample. Exact sources and bundled license texts are in
`mobile2/app/src/main/assets/editor/SOURCES.md` and its `licenses/` directory.

---

# Android Markdown rendering

The Android AI conversation uses Markwon 4.6.2 and its CommonMark parser,
with table, task-list, strikethrough, linkify, HTML and image plugins.
Markwon is distributed under the Apache License, Version 2.0:

- <https://github.com/noties/Markwon/tree/v4.6.2>
- <https://www.apache.org/licenses/LICENSE-2.0>

CommonMark Java is distributed under the BSD 2-Clause license:

- <https://github.com/commonmark/commonmark-java>

---

# Embedded Tailscale and gomobile

The server and Android client optionally embed the userspace Tailscale node
from `tailscale.com` so private Tailnet connectivity works without a public
listener, system `tailscaled`, root access, or Android VPN permission. The
Android bridge is compiled with `golang.org/x/mobile` gomobile bind. Both
projects are distributed under the BSD 3-Clause license:

- <https://github.com/tailscale/tailscale>
- <https://github.com/golang/mobile>
