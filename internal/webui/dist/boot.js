// The first script: it starts app.js, and says so when that does not come. It
// uses none of the modules, for one of them may be what is missing.
(() => {
  const key = 'onlybash-web-loads'; // how often this tab has tried by itself
  const tries = () => { try { return Number(sessionStorage.getItem(key)) || 0; } catch { return 9; } };
  const note = (n) => { try { n ? sessionStorage.setItem(key, n) : sessionStorage.removeItem(key); } catch { /* it tries once */ } };
  const tell = (title, text, again) => {
    const main = document.getElementById('main');
    if (!main) return addEventListener('DOMContentLoaded', () => tell(title, text, again), { once: true });
    const box = document.createElement('div');
    box.className = 'note';
    box.setAttribute('role', 'status');
    const add = (tag, words) => { const n = document.createElement(tag); n.textContent = words; box.append(n); return n; };
    if (title) add('h1', title);
    add('p', text).className = title ? '' : 'wait';
    if (again) {
      const b = add('button', 'Load it again');
      b.type = 'button';
      b.className = 'button main-one';
      b.addEventListener('click', () => { note(0); location.reload(); });
    }
    main.replaceChildren(box);
  };
  const slow = setTimeout(() => tell('', 'OnlyBash is loading. It takes longer than usual…', true), 4000);
  import('./app.js').then(() => { clearTimeout(slow); note(0); }, (err) => {
    clearTimeout(slow);
    const n = tries();
    // A module that failed once stays failed until the page is loaded again.
    // The address still has the code to sign in with.
    if (err instanceof TypeError && n < 3) {
      note(n + 1);
      setTimeout(() => location.reload(), 300 * 2 ** n);
      return;
    }
    if (err instanceof TypeError) tell('The page could not be loaded', 'A part of it did not come from your computer. Is onlybash web still running there?', true);
    else tell('The page does not work here', 'This browser may be too old for it. (' + String(err && err.message || err).slice(0, 200) + ')', true);
  });
})();
