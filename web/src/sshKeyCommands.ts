export interface SSHKeyInfo {
  available: boolean;
  publicKey: string;
  location: string;
}

export function windowsAuthorizedKeysCommand(publicKey: string): string {
  const safeKey = publicKey.replace(/'/g, "''");
  return [
    '$auth = "$env:ProgramData\\ssh\\administrators_authorized_keys"',
    `$pub = '${safeKey}'`,
    "if (!(Test-Path $auth)) { New-Item -ItemType File -Path $auth | Out-Null }",
    "if (@(Get-Content -Path $auth) -notcontains $pub) { Add-Content -Path $auth -Value $pub }",
    "icacls.exe $auth /inheritance:r /grant '*S-1-5-32-544:F' '*S-1-5-18:F'",
  ].join("\n");
}

export function linuxAuthorizedKeysCommand(publicKey: string): string {
  const safeKey = publicKey.replace(/'/g, "'\\''");
  return [
    "set -e",
    "mkdir -p ~/.ssh",
    "chmod 700 ~/.ssh",
    "touch ~/.ssh/authorized_keys",
    `grep -qxF -- '${safeKey}' ~/.ssh/authorized_keys || printf '%s\\n' '${safeKey}' >> ~/.ssh/authorized_keys`,
    "chmod 600 ~/.ssh/authorized_keys",
  ].join("\n");
}
