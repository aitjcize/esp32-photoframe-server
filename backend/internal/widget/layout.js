// The host of a page: puts the widgets in their places. sizes, by slot, are
// {min, max}: a widget's narrowest and widest, before it has a height.
({
  widths(sizes) {
    document.body.classList.add('measuring');
    for (const slot of document.querySelectorAll('.slot')) {
      const { min, max } = sizes[slot.id.slice(5)] ?? { min: 0, max: 0 };
      const card = slot.closest('.card');
      if (max <= 0) {
        (card ?? slot).remove();
        continue;
      }
      if (card) continue; // It has its place
      const pieces = [];
      const least = Math.max(min, 1, max / 1000);
      for (let left = max; left > 0.001; left -= least) {
        const piece = document.createElement('i');
        piece.style.width = `${Math.min(left, least)}px`;
        pieces.push(piece);
      }
      slot.replaceChildren(...pieces);
      slot.style.height = '0';
    }
    for (const zone of document.querySelectorAll('.zone:not([data-keep])')) {
      if (!zone.querySelector('.slot')) zone.remove();
    }
    const board = document.querySelector('.layout-dashboard .heading');
    if (board && !board.querySelector('.slot')) board.remove();
    // No dark band under nothing
    const overlay = document.querySelector('.overlay');
    if (overlay && !overlay.querySelector('.slot')) overlay.remove();
    if (!document.querySelector('.zone-body')) {
      document.querySelector('.divider')?.remove();
    }
    return this.places();
  },

  places() {
    return Object.fromEntries(
      [...document.querySelectorAll('.slot')].map((slot) => {
        const { x, y, width, height } = slot.getBoundingClientRect();
        // What it is drawn on, which it can't leave
        const { right, bottom } = slot
          .closest('.info-panel, .page')
          .getBoundingClientRect();
        return [slot.id.slice(5), { x, y, width, height, right, bottom }];
      })
    );
  },

  height(id, height) {
    document.getElementById(`slot-${id}`).style.height = `${height}px`;
  },

  // How high a slot can be with the others as they are
  room(id) {
    const slot = document.getElementById(`slot-${id}`);
    slot.style.height = '0';
    const px = (element, ...names) =>
      names.reduce(
        (sum, name) => sum + (parseFloat(getComputedStyle(element)[name]) || 0),
        0
      );
    const overlay = slot.closest('.overlay');
    const box = overlay ? slot.closest('.zone') : slot.closest('.info-panel');
    const children = [...box.children];
    const used =
      children.reduce(
        (sum, child) =>
          sum +
          child.getBoundingClientRect().height +
          px(child, 'marginTop', 'marginBottom'),
        0
      ) +
      px(box, 'rowGap') * (children.length - 1);
    if (overlay) {
      return window.innerHeight - px(overlay, 'paddingBottom') - used;
    }
    const strip = box.matches('.portrait > *');
    return (
      window.innerHeight * (strip ? 0.2 : 1) -
      px(box, 'paddingTop', 'paddingBottom') -
      used
    );
  },

  settle() {
    document.body.classList.remove('measuring');
    return this.places();
  },

  // Where the items are that can be seen; -1 is the photo
  boxes() {
    const box = (item, element) => {
      const { x, y, width, height } = element.getBoundingClientRect();
      return { item, x, y, width, height };
    };
    const photo = document.querySelector('.photo-area');
    return [
      ...(photo ? [box(-1, photo)] : []),
      ...[...document.querySelectorAll('.slot')].map((slot) =>
        box(Number(slot.id.slice(5)), slot.closest('.card') ?? slot)
      ),
    ];
  },

  // Pictures lie on whole pixels; the fraction is drawn into them
  async show(pictures) {
    for (const { x, y, png, text } of pictures) {
      const image = new Image();
      image.className = 'widget';
      image.alt = text;
      image.src = `data:image/png;base64,${png}`;
      image.style.left = `${x}px`;
      image.style.top = `${y}px`;
      document.body.append(image);
    }
    await Promise.all(
      [...document.images].map((image) => image.decode().catch(() => {}))
    );
  },
})
