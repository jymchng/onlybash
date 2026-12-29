// Elements. Text only ever goes in as text: there is no way here to give markup.

const allowed = /^(class|id|role|type|name|value|title|tabindex|datetime|rows|lang|dir|for|start|scope|open|checked|hidden|autocomplete|autocapitalize|spellcheck|enterkeyhint|placeholder|aria-[a-z]+)$/;

// el makes an element. In props, `on` holds listeners; all else is an
// attribute that cannot run or load anything. Children are elements or text.
export function el(tag, props, ...children) {
  const node = document.createElement(tag);
  for (const [name, value] of Object.entries(props || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (name === 'on') {
      for (const [event, listener] of Object.entries(value)) node.addEventListener(event, listener);
    } else if (allowed.test(name)) {
      node.setAttribute(name, value === true ? '' : String(value));
    } else {
      throw new Error('el: ' + name);
    }
  }
  add(node, children);
  return node;
}

export function add(node, children) {
  for (const child of children.flat()) {
    if (child !== undefined && child !== null && child !== false) node.append(child);
  }
}

// inPage is a link to a place of this page.
export function inPage(hash, props, ...children) {
  const node = el('a', props, ...children);
  node.setAttribute('href', '#' + hash);
  return node;
}

// webAddress is the address when it leads to the web, else null.
export function webAddress(text) {
  try {
    const url = new URL(text);
    return (url.protocol === 'https:' || url.protocol === 'http:') && !url.username && !url.password ? url : null;
  } catch {
    return null;
  }
}

// webLink is a link to another site, or null when it does not lead to the web.
export function webLink(address) {
  const url = webAddress(address);
  if (!url) return null;
  const node = document.createElement('a');
  node.setAttribute('href', url.href);
  node.setAttribute('target', '_blank');
  node.setAttribute('rel', 'noopener noreferrer');
  return node;
}

export function button(label, act, kind = '', props = {}) {
  return el('button', { type: 'button', class: 'button ' + kind, on: { click: act }, ...props }, label);
}
