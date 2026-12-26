// Collega la pagina del Mac al programma Windows.
'use strict';
(() => {
  const coda = [];
  const vai = () => {
    const f = window.go && window.go.main && window.go.main.App && window.go.main.App.Invia;
    if (!f) return setTimeout(vai, 30);
    while (coda.length) f(coda.shift());
  };
  const invia = o => { coda.push(JSON.stringify(o)); vai(); };
  window.iuHost = { postMessage: o => o.cmd === 'radio' ? pannelloRadio(true) : invia(o) };

  // Il pannello Radio copre quello delle app; quando si torna indietro la radio resta collegata.
  let radio;
  window.pannelloRadio = su => {
    if (su && !radio) {
      radio = document.createElement('iframe');
      radio.src = 'radio/pagina';
      radio.title = 'Radio';
      radio.style.cssText = 'position:fixed;inset:0;width:100%;height:100%;border:0;z-index:1000;background:#17191c';
      radio.onload = () => radio.contentWindow.focus();
      document.body.append(radio);
    }
    if (!radio) return;
    radio.style.display = su ? '' : 'none';
    if (su) radio.contentWindow.focus(); else { window.focus(); document.getElementById('radio').focus(); }
  };

  addEventListener('DOMContentLoaded', () => {
    // Bahnschrift è il carattere DIN di Windows
    const s = document.createElement('style');
    s.textContent = ':root{--din:Bahnschrift,"Segoe UI",sans-serif;--cond:Bahnschrift,"Arial Narrow",sans-serif}.call span{font-stretch:75%}';
    document.head.append(s);
    document.getElementById('link').placeholder = 'C:\\Program Files\\App\\app.exe';
    dispatchEvent(new Event('resize'));

    let runtimePronto = () => {
      if (!(window.runtime && window.runtime.OnFileDrop)) return setTimeout(runtimePronto, 30);
      window.runtime.OnFileDrop((x, y, p) => { IU.hover(-1, -1); invia({ cmd: 'files', x, y, links: p }); }, false);
    };
    runtimePronto();
  });
  // evidenzia il pulsante sotto il file trascinato; accetta anche i link del browser
  const web = e => !e.dataTransfer.types.includes('Files') && e.dataTransfer.types.includes('text/uri-list');
  addEventListener('dragover', e => {
    if (web(e)) { e.preventDefault(); e.dataTransfer.dropEffect = 'link'; }
    if (web(e) || e.dataTransfer.types.includes('Files')) IU.hover(e.clientX, e.clientY);
  });
  addEventListener('dragleave', e => { if (!e.relatedTarget) IU.hover(-1, -1); });
  addEventListener('drop', e => {
    if (!web(e)) return;
    e.preventDefault(); IU.hover(-1, -1);
    const l = e.dataTransfer.getData('text/uri-list').split(/\r?\n/).filter(x => x && x[0] !== '#');
    if (l.length) invia({ cmd: 'files', x: e.clientX, y: e.clientY, links: l });
  });
  addEventListener('keydown', e => { if (e.ctrlKey && e.key === ',') { e.preventDefault(); IU.openSetup(); } });
})();
