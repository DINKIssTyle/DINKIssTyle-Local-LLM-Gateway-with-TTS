// Bounded ring buffer of recently displayed AI hints for up/down HUD browsing.
export class HintHistory {
  constructor({ maxItems = 10, now = () => Date.now() } = {}) {
    this.maxItems = Math.max(1, Math.trunc(Number(maxItems) || 10));
    this.now = now;
    this.items = [];
    this.activeIndex = -1;
  }

  get length() {
    return this.items.length;
  }

  get active() {
    return this.activeIndex >= 0 && this.activeIndex < this.items.length;
  }

  record({ title = '힌트', text = '', auditMeta = null, shownAt = this.now() } = {}) {
    const cleanText = String(text || '').trim().slice(0, 2000);
    if (!cleanText) return false;
    const cleanTitle = String(title || '힌트').replace(/\s+/gu, ' ').trim().slice(0, 160) || '힌트';
    const top = this.items[0];
    if (top && top.title === cleanTitle && top.text === cleanText) {
      top.shownAt = shownAt;
      if (auditMeta) top.auditMeta = auditMeta;
      return false;
    }
    this.items.unshift({
      title: cleanTitle,
      text: cleanText,
      auditMeta,
      shownAt,
    });
    if (this.items.length > this.maxItems) {
      this.items.length = this.maxItems;
    }
    this.activeIndex = -1;
    return true;
  }

  current() {
    if (!this.active) return null;
    const item = this.items[this.activeIndex];
    const position = this.activeIndex + 1;
    const total = this.items.length;
    return {
      ...item,
      index: this.activeIndex,
      position,
      total,
      titleWithCounter: `[${position}/${total}] ${item.title}`,
    };
  }

  openLatest() {
    if (!this.items.length) return null;
    this.activeIndex = 0;
    return this.current();
  }

  // Enter browsing from a currently displayed hint (usually index 0) or idle.
  openAt(index = 0) {
    if (!this.items.length) return null;
    this.activeIndex = Math.max(0, Math.min(this.items.length - 1, Math.trunc(index) || 0));
    return this.current();
  }

  stepOlder() {
    if (!this.items.length) return { changed: false, closed: false, item: null };
    if (!this.active) {
      this.activeIndex = 0;
      return { changed: true, closed: false, item: this.current() };
    }
    if (this.activeIndex >= this.items.length - 1) {
      return { changed: false, closed: false, item: this.current() };
    }
    this.activeIndex += 1;
    return { changed: true, closed: false, item: this.current() };
  }

  stepNewer() {
    if (!this.active) return { changed: false, closed: false, item: null };
    if (this.activeIndex <= 0) {
      this.activeIndex = -1;
      return { changed: true, closed: true, item: null };
    }
    this.activeIndex -= 1;
    return { changed: true, closed: false, item: this.current() };
  }

  exit() {
    const wasActive = this.active;
    this.activeIndex = -1;
    return wasActive;
  }

  clear() {
    this.items = [];
    this.activeIndex = -1;
  }
}
