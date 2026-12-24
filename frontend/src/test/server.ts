import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';

export const server = setupServer();

interface Call {
  body: unknown;
  url: URL;
  headers: Headers;
}

type Method = 'get' | 'post' | 'put' | 'delete';

/** Prepares the answer of one endpoint and records what it was asked. */
export function answer(method: Method, path: string, body: object | ((request: Call) => object), status = 200) {
  const calls: Call[] = [];
  server.use(
    http[method](`*/api${path}`, async ({ request }) => {
      const text = await request.clone().text();
      const call = { body: text && request.headers.get('Content-Type')?.includes('json') ? (JSON.parse(text) as unknown) : text, url: new URL(request.url), headers: request.headers };
      calls.push(call);
      const result: object = typeof body === 'function' ? (body as (request: Call) => object)(call) : body;
      return result instanceof Response ? result : HttpResponse.json(result, { status });
    })
  );
  return calls;
}

export function failure(code: string, status: number) {
  return HttpResponse.json({ error: code, code }, { status });
}
