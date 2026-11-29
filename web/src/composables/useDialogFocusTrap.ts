import { nextTick, onBeforeUnmount, watch } from "vue";

const focusable = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  "[tabindex]:not([tabindex='-1'])",
].join(",");

// Keep keyboard focus inside modal content. Element Plus restores the original
// trigger on close; this hook covers Tab/Shift+Tab while the dialog is open.
export function useDialogFocusTrap(open: () => boolean, root: () => HTMLElement | undefined) {
  let previous: HTMLElement | undefined;
  let observed: HTMLElement | undefined;
  function keydown(event: KeyboardEvent) {
    const element = root();
    if (!element) return;
    if (event.key !== "Tab") return;
    const items = [...element.querySelectorAll<HTMLElement>(focusable)].filter(item => item.getClientRects().length > 0 && !item.matches(":disabled"));
    if (!items.length) { event.preventDefault(); element.focus({ preventScroll: true }); return; }
    const first = items[0], last = items[items.length - 1];
    if (event.shiftKey && (document.activeElement === first || !element.contains(document.activeElement))) {
      event.preventDefault(); last.focus({ preventScroll: true });
    } else if (!event.shiftKey && (document.activeElement === last || !element.contains(document.activeElement))) {
      event.preventDefault(); first.focus({ preventScroll: true });
    }
  }
  watch(open, async value => {
    if (value) {
      previous = document.activeElement instanceof HTMLElement ? document.activeElement : undefined;
      await nextTick();
      const element = root();
      observed = element;
      observed?.addEventListener("keydown", keydown);
      element?.querySelector<HTMLElement>(focusable)?.focus({ preventScroll: true });
    } else {
      observed?.removeEventListener("keydown", keydown);
      observed = undefined;
      previous?.focus({ preventScroll: true });
    }
  }, { flush: "post" });
  onBeforeUnmount(() => observed?.removeEventListener("keydown", keydown));
}
