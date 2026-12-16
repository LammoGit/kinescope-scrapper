"""Minimal RFC 8032 Ed25519 signer used by the KFARM agent.

The coordinator authenticates agents with HTTP Message Signatures, so the agent
only needs deterministic Ed25519 signing. This module keeps the group math in
one place instead of mixing it into the worker runtime.

RFC 8032 reference: https://www.rfc-editor.org/rfc/rfc8032
"""

import hashlib

P = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493
D = -121665 * pow(121666, P - 2, P) % P
I = pow(2, (P - 1) // 4, P)


def _sha512(data):
    return hashlib.sha512(data).digest()


def _sha512_mod_l(data):
    return int.from_bytes(_sha512(data), "little") % L


def _recover_x(y, sign):
    if y >= P:
        return None
    x2 = (y * y - 1) * pow(D * y * y + 1, P - 2, P)
    if x2 == 0:
        return None if sign else 0
    x = pow(x2, (P + 3) // 8, P)
    if (x * x - x2) % P != 0:
        x = x * I % P
    if (x * x - x2) % P != 0:
        return None
    if (x & 1) != sign:
        x = P - x
    return x


def _point_add(a, b):
    x1, y1, z1, t1 = a
    x2, y2, z2, t2 = b
    aa = (y1 - x1) * (y2 - x2) % P
    bb = (y1 + x1) * (y2 + x2) % P
    cc = 2 * t1 * t2 * D % P
    dd = 2 * z1 * z2 % P
    e = bb - aa
    f = dd - cc
    g = dd + cc
    h = bb + aa
    return (e * f % P, g * h % P, f * g % P, e * h % P)


def _point_mul(scalar, point):
    result = (0, 1, 1, 0)
    while scalar > 0:
        if scalar & 1:
            result = _point_add(result, point)
        point = _point_add(point, point)
        scalar >>= 1
    return result


def _point_compress(point):
    x, y, z, _ = point
    zinv = pow(z, P - 2, P)
    x = x * zinv % P
    y = y * zinv % P
    return int.to_bytes(y | ((x & 1) << 255), 32, "little")


_GY = 4 * pow(5, P - 2, P) % P
_GX = _recover_x(_GY, 0)
_G = (_GX, _GY, 1, _GX * _GY % P)


def _secret_expand(seed):
    digest = _sha512(seed)
    scalar = int.from_bytes(digest[:32], "little")
    scalar &= (1 << 254) - 8
    scalar |= 1 << 254
    return scalar, digest[32:]


def ed25519_public(seed):
    scalar, _ = _secret_expand(seed)
    return _point_compress(_point_mul(scalar, _G))


def ed25519_sign(seed, message):
    scalar, prefix = _secret_expand(seed)
    public = _point_compress(_point_mul(scalar, _G))
    nonce = _sha512_mod_l(prefix + message)
    encoded_r = _point_compress(_point_mul(nonce, _G))
    challenge = _sha512_mod_l(encoded_r + public + message)
    signature = (nonce + challenge * scalar) % L
    return encoded_r + int.to_bytes(signature, 32, "little")
