import test from 'node:test';
import assert from 'node:assert/strict';
import { harness } from './harness.mjs';

const link = 'https://tessaro.invalid/i/AAAAAAAAAAAAAAAAAAAAAA#v=2&ik='
  + 'A'.repeat(43) + '&ek=' + 'A'.repeat(43) + '&fp=' + 'a'.repeat(64) + '&mh=' + 'b'.repeat(64);

test('only human composer sends explicit invitation links to the private helper', async () => {
  for (const kind of ['composer', 'bridge', 'plugin', 'peer']) {
    const h = await harness();
    const event = { text: 'private owner prose <' + link + '>', origin: { kind } };
    await h.hooks.get('prompt.submit')(h.$, event, async value => value);
    const request = h.requests.find(r => r.url.endsWith('/owner-boundary'));
    if (kind === 'composer') {
      assert.deepEqual(JSON.parse(request.init.body), { session: '11111111-1111-4111-8111-111111111111', invitation_links: [link] });
    } else if (request) {
      assert.equal(JSON.parse(request.init.body).invitation_links, undefined);
    }
    assert.ok(!h.requests.some(r => r.init.body?.includes('private owner prose')));
  }
});

test('invitation extraction has a count and link length bound', async () => {
  const h = await harness();
  const event = { text: Array(40).fill(link).join('\n'), origin: { kind: 'composer' } };
  await h.hooks.get('prompt.submit')(h.$, event, async value => value);
  const request = h.requests.find(r => r.url.endsWith('/owner-boundary'));
  assert.equal(JSON.parse(request.init.body).invitation_links.length, 32);
});

test('composer keeps a v2 capability out of model input and ignores other origins', async () => {
  const h = await harness();
  const raw = 'https://tessaro.invalid/i/AAAAAAAAAAAAAAAAAAAAAA#v=2&ik=' + 'X'.repeat(43) + '&ops=123';
  const other = raw.replace('tessaro.invalid', 'example.net');
  const event = { text: 'Join <' + raw + '> and keep ' + other, origin: { kind: 'composer' } };
  const output = await h.hooks.get('prompt.submit')(h.$, event, async value => value);
  const req = h.requests.find(r => r.url.endsWith('/owner-boundary'));
  assert.deepEqual(JSON.parse(req.init.body).invitation_links, [raw]);
  assert.equal(output.text.includes(raw), false);
  assert.ok(output.text.includes(other));
});

test('even without a helper the owner capability cannot leak to the model', async () => {
  const h = await harness();
  const raw = 'https://tessaro.invalid/i/AAAAAAAAAAAAAAAAAAAAAA#v=2&ik=secret';
  const event = { text: '/join ' + raw, origin: { kind: 'composer' } };
  const result = await h.hooks.get('prompt.submit')(h.$, event, async value => value);
  assert.ok(!result.text.includes('secret'));
});

test('mask bridge, plugin, peer and unknown sources without granting a join', async () => {
  const h = await harness();
  for (const kind of ['bridge', 'plugin', 'peer', 'future']) {
    for (const raw of [link, link.replace('https://tessaro.invalid', 'HTTPS://TESSARO.INVALID'),
      link.slice(8), link.replace('&ek=', '\n  &ek='), link.replace('A'.repeat(43), 'A'.repeat(15) + '\r\n' + 'A'.repeat(28))]) {
      const e = { text: 'before ' + raw + ' after', origin: { kind } };
      const result = await h.hooks.get('prompt.submit')(h.$, e, async value => value);
      assert.equal(result.text, 'before [Tessaro invitation hidden] after');
    }
  }
  assert.ok(!h.requests.some(r => r.init.body?.includes('invitation_links')));
});

test('slash command redacts args and preserves other command fields', async () => {
  const h = await harness();
  for (const kind of ['composer','bridge']) {
    const e = { command: 'tessaro:tessaro', args: 'join ' + link, origin: { kind } };
    const result = await h.hooks.get('command.run')(h.$, e, async value => value);
    assert.deepEqual(result, { ...e, args: 'join [Tessaro invitation hidden]' });
  }
  assert.ok(!h.requests.some(r => r.init.body?.includes('invitation_links')));
});

test('mask every link after the extraction limit without removing following prose', async () => {
  const h = await harness();
  const raw = link + '&exp=123&box=synthetic&ops=123';
  const e = { text: Array(35).fill(raw).join('\n') + '\nnext paragraph', origin: { kind: 'bridge' } };
  const result = await h.hooks.get('prompt.submit')(h.$, e, async value => value);
  assert.equal(result.text, Array(35).fill('[Tessaro invitation hidden]').join('\n') + '\nnext paragraph');
});

test('an invitation wrapped inside its host or route is hidden, not repaired for joining', async () => {
  const h = await harness();
  const raw = link + '&exp=123&box=synthetic&ops=123';
  for (const at of [11, 20, 24, 29, 59, 87, raw.length - 5]) {
    const e = { text: raw.slice(0, at) + '\n' + raw.slice(at) + '\ncontinue', origin: { kind: 'bridge' } };
    const result = await h.hooks.get('prompt.submit')(h.$, e, async value => value);
    assert.equal(result.text, '[Tessaro invitation hidden]\ncontinue');
  }
  assert.ok(!h.requests.some(r => r.init.body?.includes('invitation_links')));
});
