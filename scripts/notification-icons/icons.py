bunny=('<g transform="translate(512 470) scale(0.78) translate(-512 -640)">'
 '<g fill="#fff3fa"><ellipse cx="400" cy="456" rx="78.4" ry="210" transform="rotate(-10 400 456)"/>'
 '<ellipse cx="624" cy="456" rx="78.4" ry="210" transform="rotate(10 624 456)"/>'
 '<path d="M316 778a196 126 0 0 1 392 0a196 126 0 0 1-392 0Z"/></g>'
 '<g fill="#3b2a4a" stroke="#3b2a4a" stroke-width="10" stroke-linecap="round" stroke-linejoin="round">'
 '<g stroke="none"><rect x="418" y="748" width="28" height="44" rx="14"/><rect x="578" y="748" width="28" height="44" rx="14"/></g>'
 '<path d="M488 800h48l-24 22Z"/><path fill="none" d="M512 822q0 20-26 22M512 822q0 20 26 22"/></g></g>')
badges={
 "turn.ended": ("#22a06b", '<path d="M-58 4l38 38 78-80" fill="none" stroke="#fff" stroke-width="34" stroke-linecap="round" stroke-linejoin="round"/>'),
 "turn.failed": ("#e5484d", '<path d="M-44-44l88 88M44-44l-88 88" stroke="#fff" stroke-width="34" stroke-linecap="round"/>'),
 "input.needed": ("#f5a524", '<path d="M-38-30a38 38 0 1 1 52 35c-12 5-14 12-14 26" fill="none" stroke="#fff" stroke-width="30" stroke-linecap="round"/><circle cx="0" cy="66" r="18" fill="#fff"/>'),
 "agent.notified": ("#3e7bfa", '<path d="M-62-46h124a20 20 0 0 1 20 20v62a20 20 0 0 1-20 20h-60l-40 34v-34h-24a20 20 0 0 1-20-20v-62a20 20 0 0 1 20-20Z" fill="#fff"/>'),
}
for k,(c,g) in badges.items():
    svg=(f'<svg xmlns="http://www.w3.org/2000/svg" width="1024" height="1024" viewBox="0 0 1024 1024">'
     '<defs><linearGradient id="bg" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#bd70ff"/><stop offset="1" stop-color="#6b2ed1"/></linearGradient></defs>'
     f'<rect width="1024" height="1024" rx="230" fill="url(#bg)"/>{bunny}'
     f'<g transform="translate(760 760)"><circle r="168" fill="{c}" stroke="#fff" stroke-width="28"/>{g}</g></svg>\n')
    open(f"{k}.svg","w").write(svg)
