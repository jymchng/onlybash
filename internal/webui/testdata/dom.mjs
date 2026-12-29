// As much of a document as the modules need to build elements. It has no way
// to take markup, as the page has none.
class Node {
  childNodes = [];
  parentNode = null;
  append(...all) {
    for (let n of all) {
      if (!(n instanceof Node)) n = new Text(String(n));
      if (n.nodeName === '#fragment') { this.append(...n.childNodes.splice(0)); continue; }
      n.remove();
      n.parentNode = this;
      this.childNodes.push(n);
    }
  }
  remove() {
    const at = this.parentNode?.childNodes.indexOf(this) ?? -1;
    if (at >= 0) this.parentNode.childNodes.splice(at, 1);
    this.parentNode = null;
  }
  replaceWith(...all) {
    const p = this.parentNode, at = p.childNodes.indexOf(this), rest = p.childNodes.splice(at);
    rest.shift();
    p.append(...all, ...rest);
  }
  get firstChild() { return this.childNodes[0] || null; }
  get textContent() { return this.childNodes.map((n) => n.textContent).join(''); }
}
class Text extends Node {
  constructor(data) { super(); this.data = data; }
  get nodeName() { return '#text'; }
  get textContent() { return this.data; }
}
class Element extends Node {
  constructor(tag) { super(); this.nodeName = tag.toUpperCase(); this.attributes = {}; }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  set className(value) { this.attributes.class = value; }
  addEventListener() {}
}
globalThis.document = {
  createElement: (tag) => new Element(tag),
  createDocumentFragment: () => Object.assign(new Node(), { nodeName: '#fragment' }),
};

// shape writes elements as a(…) with their text in quotes.
export function shape(node) {
  if (node.nodeName === '#text') return JSON.stringify(node.data);
  const inside = node.childNodes.map(shape).join(' ');
  return node.nodeName === '#fragment' ? inside : `${node.nodeName.toLowerCase()}(${inside})`;
}
export function all(node, tag) {
  return node.childNodes.flatMap((n) => [...(n.nodeName === tag.toUpperCase() ? [n] : []), ...all(n, tag)]);
}
