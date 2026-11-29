/// <reference types="node" />
import fs from 'node:fs';
import { expect, it } from 'vitest';

// theme-init.js has no hash in its name: a long-cached copy would keep an old list of themes, so a new theme would
// start as the default on every load until the cache expired (light themes design 2026-11-29)
it('nginx never lets the browser keep theme-init.js', () => {
    const conf = fs.readFileSync(`${process.cwd()}/nginx.conf`, 'utf8');
    const block = conf.match(/location = \/theme-init\.js \{([^}]*)\}/)?.[1] ?? '';
    expect(block).toMatch(/add_header Cache-Control "no-cache"/);
});
