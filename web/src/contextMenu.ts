export function contextMenuPosition(point: { x: number; y: number }, element: HTMLElement) {
  const rect = element.getBoundingClientRect();
  const viewport = window.visualViewport;
  const left = viewport?.offsetLeft || 0, top = viewport?.offsetTop || 0;
  const width = viewport?.width || window.innerWidth, height = viewport?.height || window.innerHeight;
  return { x: Math.max(left + 6, Math.min(point.x, left + width - (element.offsetWidth || rect.width) - 6)), y: Math.max(top + 6, Math.min(point.y, top + height - (element.offsetHeight || rect.height) - 6)) };
}
export function contextMenuKey(event: KeyboardEvent, element: HTMLElement | undefined, close: () => void) {
  event.stopPropagation();
  if (event.key === 'Escape' || event.key === 'Tab') { event.preventDefault(); close(); return; }
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
  event.preventDefault();
  const buttons = [...(element?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') || [])];
  if (!buttons.length) return;
  const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
  const target = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1 : (index + (event.key === 'ArrowUp' ? -1 : 1) + buttons.length) % buttons.length;
  buttons[target]?.focus({ preventScroll: true });
  buttons[target]?.scrollIntoView({ block: 'nearest' });
}

export function bindLongPress(element: HTMLElement, handler: (x: number, y: number) => void, delay = 500) {
  let timer: number | undefined, startX = 0, startY = 0, active = false, longPressAt = 0;
  const clear = () => { window.clearTimeout(timer); timer = undefined; active = false; };
  const down = (event: PointerEvent) => {
    if (event.pointerType !== 'touch' || event.button !== 0) return;
    clear(); startX = event.clientX; startY = event.clientY; active = true;
    timer = window.setTimeout(() => { if (!active) return; active = false; longPressAt = Date.now(); handler(startX, startY); }, delay);
  };
  const move = (event: PointerEvent) => { if (timer && Math.hypot(event.clientX - startX, event.clientY - startY) > 8) clear(); };
  const finish = () => clear();
  const suppressClick = (event: MouseEvent) => {
    if (Date.now() - longPressAt > 800) return;
    longPressAt = 0; event.preventDefault(); event.stopImmediatePropagation();
  };
  const cleanupHandlers = () => {
    element.removeEventListener('pointerdown', down); element.removeEventListener('pointermove', move);
    element.removeEventListener('pointerup', finish); element.removeEventListener('pointercancel', finish);
    element.removeEventListener('pointerleave', finish);
    element.removeEventListener('click', suppressClick, true);
  };
  element.addEventListener('pointerdown', down, { passive: true });
  element.addEventListener('pointermove', move, { passive: true });
  element.addEventListener('pointerup', finish, { passive: true });
  element.addEventListener('pointercancel', finish, { passive: true });
  element.addEventListener('pointerleave', finish, { passive: true });
  element.addEventListener('click', suppressClick, true);
  return cleanupHandlers;
}
