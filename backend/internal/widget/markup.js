// The host of a page: puts the widgets in their places. It only goes by what
// we put there: the page's own classes can be any. sizes, by slot, are
// {min, max}: a widget's narrowest and widest, before it has a height.
({
  slots() {
    return [...document.querySelectorAll("widget-slot")];
  },
  card(slot) {
    return slot.parentElement.hasAttribute("is-card");
  },

  size(slot) {
    const { width, height } = getComputedStyle(slot);
    return [parseFloat(width) || 0, parseFloat(height) || 0];
  },

  widths(sizes) {
    for (const slot of this.slots()) {
      const { min, max } = sizes[slot.id.slice(5)] ?? { min: 0, max: 0 };
      if (max <= 0) {
        slot.parentElement.remove();
        continue;
      }
      if (this.card(slot)) continue;
      const pieces = [];
      const least = Math.max(min, 1, max / 1000);
      for (let left = max; left > 0.001; left -= least) {
        const piece = document.createElement("i");
        piece.style.width = `${Math.min(left, least)}px`;
        pieces.push(piece);
      }
      slot.replaceChildren(...pieces);
      slot.style.height = "0";
    }
    return this.places();
  },

  places() {
    return Object.fromEntries(
      this.slots().map((slot) => {
        const { x, y } = slot.getBoundingClientRect();
        // Before the page turns or scales it, which it does with the picture
        const [width, height] = this.size(slot);
        // What it is drawn on, which it can't leave
        let right = innerWidth;
        let bottom = innerHeight;
        let turned = false;
        for (let on = slot.parentElement; on; on = on.parentElement) {
          const { overflow, transform, rotate, scale } = getComputedStyle(on);
          turned ||= [transform, rotate, scale].some((t) => t !== "none");
          if (overflow === "visible") continue;
          const edge = on.getBoundingClientRect();
          right = Math.min(right, edge.right);
          bottom = Math.min(bottom, edge.bottom);
        }
        // Turned or scaled, the two can't be compared; the page cuts it then
        if (turned) {
          right = x + width;
          bottom = y + height;
        }
        return [slot.id.slice(5), { x, y, width, height, right, bottom }];
      }),
    );
  },

  height(id, height) {
    const slot = document.getElementById(`slot-${id}`);
    if (slot) slot.style.height = `${height}px`;
  },

  // How high a slot can be with the others as they are: what is left in the
  // first element around it that doesn't grow with it
  room(id) {
    const slot = document.getElementById(`slot-${id}`);
    if (!slot) return 0;
    const px = (element, ...names) =>
      names.reduce(
        (sum, name) => sum + (parseFloat(getComputedStyle(element)[name]) || 0),
        0,
      );
    const heights = (elements, height) => {
      slot.style.height = height;
      return elements.map((element) => element.clientHeight);
    };
    // Where things start, not in the middle of or at the end of what is left
    const undo = [];
    const set = (element, name, value) => {
      const had = element.style.getPropertyValue(name);
      const how = element.style.getPropertyPriority(name);
      undo.push(() => element.style.setProperty(name, had, how));
      element.style.setProperty(name, value, "important");
    };
    const pack = (box) => {
      if (isColumn(box)) set(box, "justify-content", "flex-start");
      else set(box, "align-content", "start");
      for (const child of box.children) {
        for (const side of ["margin-top", "margin-bottom"]) {
          if (child.computedStyleMap().get(side)?.value === "auto") {
            set(child, side, "0");
          }
        }
      }
    };
    const isColumn = (box) => {
      const { display, flexFlow } = getComputedStyle(box);
      // Not one that goes on in another column
      return (
        display === "flex" && /^column(-reverse)?( nowrap)?$/.test(flexFlow)
      );
    };
    let inner = slot;
    let box = slot.parentElement;
    let most = 0;
    for (; box !== document.body; inner = box, box = box.parentElement) {
      if (isColumn(box) || getComputedStyle(box).display === "grid") pack(box);
      const [high] = heights([box], "9999px");
      const [higher] = heights([box], "19999px");
      most = high;
      if (high === higher) break;
    }
    if (box === document.body) most = innerHeight;
    slot.style.height = "0";
    const at = (element) => element.getBoundingClientRect();
    const mine = at(inner);
    // Those above and below, not beside it
    const column = [...box.children].filter(
      (child) =>
        child === inner ||
        (!["absolute", "fixed"].includes(getComputedStyle(child).position) &&
          at(child).height > 0 &&
          (isColumn(box) ||
            (at(child).left < mine.right - 1 &&
              at(child).right > mine.left + 1))),
    );
    const top = Math.min(...column.map((c) => at(c).top - px(c, "marginTop")));
    const bottom = Math.max(
      ...column.map((c) => at(c).bottom + px(c, "marginBottom")),
    );
    const all = most - px(box, "paddingTop", "paddingBottom");
    const left = all - (bottom - top);
    // Others take all there is, but would do with less
    const others = column.filter((child) => child !== inner);
    const full = heights(others, "0");
    const least = heights(others, "9999px");
    slot.style.height = "0";
    undo.reverse().forEach((one) => one());
    const spare = full.reduce(
      (sum, h, i) => sum + Math.max(h - least[i], 0),
      0,
    );
    return Math.max(left, Math.min(left + spare, all * 0.3));
  },

  settle() {
    return this.places();
  },

  boxes() {
    return [...document.querySelectorAll("widget, placeholder")].map(
      (widget) => {
        const { x, y, width, height } = widget.getBoundingClientRect();
        const slot = widget.querySelector(":scope > widget-slot");
        const item = slot
          ? Number(slot.id.slice(5))
          : Number(widget.getAttribute("is-photo") ?? -1);
        return { item, id: widget.id, x, y, width, height };
      },
    );
  },

  // In their places, so what the page has over them stays there
  async show(pictures) {
    // As wide as what it was measured with, which goes
    const wide = this.slots().map((slot) => this.size(slot)[0]);
    this.slots().forEach((slot, i) => (slot.style.width = `${wide[i]}px`));
    for (const { item, x, y, type, data, text } of pictures) {
      const slot = document.getElementById(`slot-${item}`);
      if (!slot) continue;
      const at = slot.getBoundingClientRect();
      const image = new Image();
      image.alt = text;
      image.src = `data:${type};base64,${data}`;
      image.style.left = `${x - at.x}px`;
      image.style.top = `${y - at.y}px`;
      slot.replaceChildren(image);
    }
    await Promise.all(
      [...document.images].map((image) => image.decode().catch(() => {})),
    );
  },
});
