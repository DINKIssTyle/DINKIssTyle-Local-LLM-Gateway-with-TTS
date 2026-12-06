// Pure text header layout: 0 bitmap header icons to avoid BLE image refresh lag.
// Standard: left notice (x=0, w=396) + right clock|battery (x=400, w=176).
// Compact (AI / CHAT): single full-width status line (x=0, w=576), no clock|battery.
export function headerLayout(translate, { compact = false, iconOnly = false } = {}) {
  const isCompact = !translate && (compact || iconOnly);
  if (isCompact) {
    return {
      compact: true,
      iconOnly: true,
      x: 0,
      width: 576,
      showStatus: false,
      key: 'text-compact',
    };
  }
  return {
    compact: false,
    iconOnly: false,
    x: 0,
    width: 396,
    showStatus: true,
    key: 'text-standard',
  };
}
