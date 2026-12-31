// The host's side of a widget's page
({
  root: document.getElementById('widget-root'),

  async ready() {
    await widget.ready;
    this.root.getBoundingClientRect(); // Fonts load once something uses them
    await document.fonts.ready;
    await Promise.all(
      [...document.images].map((image) => image.decode().catch(() => {}))
    );
    return { ...this.widths(), problems: window.widgetProblems };
  },

  // Its narrowest and widest without a fixed width, 0 with nothing to show
  widths() {
    if (this.root.classList.contains('card')) {
      const shows =
        this.root.innerText.trim() || this.root.querySelector('img, svg, canvas');
      return shows ? { min: 1, max: 1 } : { min: 0, max: 0 };
    }
    const width = (value) => {
      this.root.style.width = value;
      return this.root.getBoundingClientRect().width;
    };
    const min = width('min-content');
    const max = width('max-content');
    const empty = this.root.getBoundingClientRect().height === 0;
    return empty ? { min: 0, max: 0 } : { min, max };
  },

  // Leaves out [data-drop] elements from the last on until the rest fits, but
  // never the first
  fit(width, height) {
    const card = this.root.classList.contains('card');
    this.root.style.width = `${width}px`;
    if (card) this.root.style.height = `${height}px`;
    const high = () =>
      card
        ? this.root.scrollHeight
        : this.root.getBoundingClientRect().height;
    const shown = [...this.root.querySelectorAll('[data-drop]')].filter(
      (element) => element.style.display !== 'none'
    );
    let dropped = 0;
    for (let i = shown.length - 1; i > 0 && high() > height + 0.5; i--) {
      shown[i].style.display = 'none';
      dropped++;
    }
    return { height: high(), dropped };
  },

  // Its place on the picture: past the whole pixel, and how far it reaches
  place(x, y) {
    this.root.style.left = `${x}px`;
    this.root.style.top = `${y}px`;
    return {
      width: this.root.scrollWidth,
      height: this.root.scrollHeight,
      text: this.root.innerText.trim().replace(/\s+/g, ' '),
      problems: window.widgetProblems,
    };
  },
})
