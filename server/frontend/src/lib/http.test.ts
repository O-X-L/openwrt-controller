import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError, describeFailure, parseJsonBody } from './http.ts';

test('a JSON body is parsed', () => {
	assert.deepEqual(parseJsonBody(200, '{"a":[1,2]}', '/api/x'), { a: [1, 2] });
	assert.deepEqual(parseJsonBody(201, '[]', '/api/x'), []);
});

test('a web page where JSON was expected is called what it is', () => {
	for (const html of ['<!doctype html><html>...', '<!DOCTYPE html>\n<html lang="en">', '  <html><body>login</body></html>']) {
		assert.throws(
			() => parseJsonBody(200, html, '/api/stats_group/2/devices'),
			(err: unknown) => {
				assert.ok(err instanceof ApiError);
				assert.equal(err.status, 200);
				assert.match(err.body, /\/api\/stats_group\/2\/devices answered with a web page, not JSON/);
				assert.match(err.body, /does not know this endpoint/);
				assert.match(err.body, /older controller than this page/);
				return true;
			}
		);
	}
});

test('any other non-JSON body is reported as not JSON', () => {
	assert.throws(() => parseJsonBody(200, 'plain text', '/api/x'), /\/api\/x answered with something that is not JSON/);
	assert.throws(() => parseJsonBody(200, '', '/api/x'), /not JSON/);
});

test('failures are described briefly, with the status and the first line of the body', () => {
	assert.equal(describeFailure(new ApiError(404, 'Unknown API endpoint: GET /api/x\n')), '404: Unknown API endpoint: GET /api/x');
	assert.equal(describeFailure(new ApiError(500, 'Failed to get device stats\nmore')), '500: Failed to get device stats');
	assert.equal(describeFailure(new ApiError(502, '')), 'HTTP 502');
	assert.equal(describeFailure(new TypeError('Failed to fetch')), 'the controller is not reachable');
	assert.equal(describeFailure('boom'), 'the controller is not reachable');
});

test('the message names the server that answered, so a wrong API address is visible', () => {
	assert.throws(
		() => parseJsonBody(200, '<!doctype html><html></html>', '/api/stats_group/2/devices', 'http://localhost:5173/api/stats_group/2/devices', false),
		(err: unknown) => {
			assert.ok(err instanceof ApiError);
			assert.match(err.body, /the server at http:\/\/localhost:5173 does not know this endpoint/);
			return true;
		}
	);
});

test('a redirect to the login page is reported as an expired session, not as a missing endpoint', () => {
	assert.throws(
		() => parseJsonBody(200, '<!doctype html><html>login</html>', '/api/groups', 'http://localhost:8443/login', true),
		(err: unknown) => {
			assert.ok(err instanceof ApiError);
			assert.match(err.body, /\/api\/groups was redirected to http:\/\/localhost:8443\/login - the session has expired, log in again/);
			assert.doesNotMatch(err.body, /does not know this endpoint/);
			return true;
		}
	);
});

test('a web page with no usable URL still gives a sensible message', () => {
	assert.throws(() => parseJsonBody(200, '<html></html>', '/api/x'), /the server does not know this endpoint/);
	assert.throws(() => parseJsonBody(200, '<html></html>', '/api/x', 'not a url', false), /the server does not know this endpoint/);
});
