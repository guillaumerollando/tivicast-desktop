"""Valeurs de référence du code tapé à la main, calculées sans le programme (voir pairing_test.go et openapi.yaml)."""
import base64
import hashlib
import hmac

fingerprint = bytes(range(32))
key = hashlib.pbkdf2_hmac("sha256", b"K7QM4XPD", b"tivicast-pair-v1" + fingerprint, 100_000, 32)
for side in ("phone", "pc"):
    mac = hmac.new(key, f"{side}|0123456789abcdef".encode(), "sha256").digest()
    print(side, base64.urlsafe_b64encode(mac).rstrip(b"=").decode())
