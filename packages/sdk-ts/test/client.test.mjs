import assert from 'node:assert/strict';
import test from 'node:test';
import { ImgDeliveryClient, ImgDeliveryError } from '../dist/index.js';

test('upload sends multipart form data with Bearer auth', async () => {
  let capturedUrl = '';
  let capturedInit;

  const client = new ImgDeliveryClient({
    baseUrl: 'https://img.example.com/',
    apiKey: 'app-key-123',
    fetch: async (url, init) => {
      capturedUrl = String(url);
      capturedInit = init;
      return new Response(
        JSON.stringify({
          request_id: 'req-1',
          app_id: 'app-a',
          preset: 'default',
          asset_id: 'hero-1',
          duration_ms: 42,
          variants: [],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      );
    },
  });

  const res = await client.upload({
    file: new Uint8Array([1, 2, 3]),
    filename: 'hero.png',
    preset: 'default',
    asset_id: 'hero-1',
    path_prefix: 'blog/2026',
  });

  assert.equal(capturedUrl, 'https://img.example.com/v1/images');
  assert.equal(capturedInit.method, 'POST');
  assert.equal(new Headers(capturedInit.headers).get('Authorization'), 'Bearer app-key-123');
  assert.ok(capturedInit.body instanceof FormData);
  assert.equal(capturedInit.body.get('preset'), 'default');
  assert.equal(capturedInit.body.get('asset_id'), 'hero-1');
  assert.equal(capturedInit.body.get('path_prefix'), 'blog/2026');
  assert.equal(res.asset_id, 'hero-1');
});

test('preview hits /v1/images/preview and serializes inline variants', async () => {
  let capturedUrl = '';
  let capturedBody;

  const client = new ImgDeliveryClient({
    baseUrl: 'http://localhost:8080',
    apiKey: 'k',
    fetch: async (url, init) => {
      capturedUrl = String(url);
      capturedBody = init.body;
      return new Response(
        JSON.stringify({
          request_id: 'req-2',
          app_id: 'app-a',
          preset: 'custom',
          duration_ms: 12,
          process_ms: 10,
          source: { format: 'png', width: 800, height: 600 },
          variants: [],
        }),
        { status: 200 },
      );
    },
  });

  const res = await client.preview({
    file: new Blob(['abc']),
    variants: [{ name: 'thumb', format: 'webp', width: 200, height: 200, fit: 'cover' }],
    keep_original: false,
  });

  assert.equal(capturedUrl, 'http://localhost:8080/v1/images/preview');
  assert.equal(capturedBody.get('keep_original'), 'false');
  assert.equal(
    capturedBody.get('variants'),
    JSON.stringify([{ name: 'thumb', format: 'webp', width: 200, height: 200, fit: 'cover' }]),
  );
  assert.equal(res.process_ms, 10);
});

test('listPresets and delete use expected endpoints and query params', async () => {
  const calls = [];
  const client = new ImgDeliveryClient({
    baseUrl: 'http://localhost:8080',
    apiKey: 'k',
    fetch: async (url, init) => {
      calls.push({ url: String(url), method: init.method });
      return new Response(JSON.stringify({ request_id: 'r', app_id: 'app-a', presets: {}, deleted_count: 2 }), {
        status: 200,
      });
    },
  });

  await client.listPresets();
  await client.delete('asset_1', { path_prefix: 'users/42' });

  assert.deepEqual(calls, [
    { url: 'http://localhost:8080/v1/presets', method: 'GET' },
    { url: 'http://localhost:8080/v1/images/asset_1?path_prefix=users%2F42', method: 'DELETE' },
  ]);
});

test('maps API error envelope to ImgDeliveryError', async () => {
  const client = new ImgDeliveryClient({
    baseUrl: 'http://localhost:8080',
    apiKey: 'bad',
    fetch: async () =>
      new Response(
        JSON.stringify({
          error: { code: 'unauthorized', message: 'invalid API key', request_id: 'req-err' },
        }),
        { status: 401 },
      ),
  });

  await assert.rejects(
    () => client.listPresets(),
    (err) =>
      err instanceof ImgDeliveryError &&
      err.status === 401 &&
      err.code === 'unauthorized' &&
      err.requestId === 'req-err' &&
      err.message === 'invalid API key',
  );
});
