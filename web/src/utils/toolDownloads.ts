export function downloadToolFile(path: string) {
  const link = document.createElement("a");
  link.href = path;
  link.click();
}

export async function downloadToolBlob(blob: Blob, name: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(blob);
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
