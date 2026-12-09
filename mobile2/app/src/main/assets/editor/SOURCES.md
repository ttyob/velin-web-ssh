# Android code editor assets

Sora Editor and language-textmate 0.23.6 are loaded as unmodified Maven AARs:
https://github.com/Rosemoe/sora-editor/tree/0.23.6
License: LGPL-2.1-or-later, reproduced in licenses/sora-editor-LICENSE.txt.
The Kotlin grammar and language configuration are from that release's
app/src/main/assets/textmate/kotlin directory.

All other grammars and language configurations originate from
Microsoft VS Code 1.95.3, extensions/<language>/syntaxes and the corresponding
language configuration files:
https://github.com/microsoft/vscode/tree/1.95.3/extensions
JavaScript configuration: extensions/javascript/javascript-language-configuration.json.
TypeScript and TSX: extensions/typescript-basics.
Python: extensions/python/syntaxes/MagicPython.tmLanguage.json.
Shell: extensions/shellscript/syntaxes/shell-unix-bash.tmLanguage.json.
Markdown: extensions/markdown-basics.
C and C++: extensions/cpp.
Licenses and upstream third-party attributions are included in licenses/.
Individual grammar files retain their upstream source and author metadata.
The XML grammar corrects the JSP-comment rule: its end/name fields belong
on the rule, rather than inside the numeric captures map. Other files are
unmodified.

dark.json, light.json and languages.json are Jeex Terminal configuration.
