const protectedRoots = [
  "/bin",
  "/boot",
  "/dev",
  "/etc",
  "/lib",
  "/lib32",
  "/lib64",
  "/libx32",
  "/proc",
  "/root",
  "/run",
  "/sbin",
  "/sys",
  "/usr",
  "/var",
  "/System",
  "/Library",
  "/Applications",
  "/private",
  "/cores",
  "/selinux",
  "/snap",
  "/ostree",
];

function normalizedRemotePath(value: string) {
  const parts: string[] = [];
  for (const part of value.split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") parts.pop();
    else parts.push(part);
  }
  return `/${parts.join("/")}`;
}

export function isProtectedSystemPath(value: string) {
  const remotePath = normalizedRemotePath(value);
  return protectedRoots.some((root) => remotePath === root || remotePath.startsWith(`${root}/`));
}

export function fileShareBlockReason(value: string) {
  if (!value.trim().startsWith("/")) return "只能分享服务器绝对路径中的普通文件";
  return isProtectedSystemPath(value) ? "系统目录中的文件不能分享" : "";
}
