// Checks the signature a Redpact runtime puts on each card. Kept apart from
// lib.js, which the panels bundle for the browser, because it needs Node's
// crypto.

import { createHmac, timingSafeEqual } from 'node:crypto';

// SIGNATURE_HEADER is Redpact's report.SignatureHeader.
export const SIGNATURE_HEADER = 'x-redpact-signature';

// sign is Redpact's report.Sign: "sha256=" and the hex HMAC-SHA256 of body.
export function sign(body, key) {
  return 'sha256=' + createHmac('sha256', key).update(body, 'utf8').digest('hex');
}

// verified reports whether signature is body's under key, in constant time.
export function verified(body, signature, key) {
  if (!key || typeof signature !== 'string') {
    return false;
  }
  const want = Buffer.from(sign(body, key));
  const got = Buffer.from(signature);
  return want.length === got.length && timingSafeEqual(want, got);
}

