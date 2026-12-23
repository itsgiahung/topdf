"""guard.py IN OUT: makes every loop and function of a wasm program count, and
call its import `tick` once in a while. So Go can end a conversion that takes
too long, and its garbage collector need not wait for one. The check that wazero
has for this leaves the program at every turn of a loop: seven times slower.
"""
import sys

EVERY = 1 << 20
code = memoryview(open(sys.argv[1], "rb").read())


def uint(at):
    value = shift = 0
    while True:
        byte = code[at]
        at += 1
        value |= (byte & 127) << shift
        shift += 7
        if byte < 128:
            return value, at


def skip(at, times=1):
    for _ in range(times):
        while code[at] > 127:
            at += 1
        at += 1
    return at


def leb(value):
    out = bytearray()
    while value > 127:
        out.append(value & 127 | 128)
        value >>= 7
    return bytes(out + bytes([value]))


def signed(value):
    out = bytearray()
    while value > 63:
        out.append(value & 127 | 128)
        value >>= 7
    return bytes(out + bytes([value]))


def vector(size, at):
    """The end of a br_table or a typed select."""
    count, at = uint(at)
    return skip(at, count + size)


BULK = {8: 2, 9: 1, 10: 2, 11: 1, 12: 2, 13: 1, 14: 2, 15: 1, 16: 1, 17: 1}


def after(op, at):
    """The end of what follows an instruction."""
    if op in (0x02, 0x03, 0x04, 0x0C, 0x0D, 0x10, 0x12, 0x3F, 0x40, 0x41, 0x42, 0xD0, 0xD2) or 0x20 <= op <= 0x26:
        return skip(at)
    if op in (0x11, 0x13) or 0x28 <= op <= 0x3E:
        return skip(at, 2)
    if op == 0x0E:
        return vector(1, at)
    if op == 0x1C:
        return vector(0, at)
    if op == 0x43:
        return at + 4
    if op == 0x44:
        return at + 8
    if op == 0xFC:
        kind, at = uint(at)
        return skip(at, BULK.get(kind, 0))
    if op == 0xFD:  # vectors
        kind, at = uint(at)
        if kind < 12 or kind in (92, 93):
            return skip(at, 2)
        if kind in (12, 13):
            return at + 16
        if 84 <= kind <= 91:
            return skip(at, 3)
        return at + 1 if 21 <= kind <= 34 else at
    assert op < 0xC5 or op == 0xD1, f"instruction {op:#x} is not known here"
    return at


def guarded(at, end, check):
    out = bytearray()
    count, at = uint(at)
    out += leb(count)
    for _ in range(count):
        size, at = uint(at)
        stop, start = at + size, at
        groups, at = uint(at)
        for _ in range(groups):
            at = skip(at) + 1
        body = bytearray(code[start:at]) + check
        done = at
        while at < stop:
            op = code[at]
            at = after(op, at + 1)
            if op == 0x03:
                body += code[done:at]
                body += check
                done = at
        assert at == stop
        body += code[done:stop]
        out += leb(len(body)) + body
    assert at == end
    return bytes(out)


out, at, check = bytearray(code[:8]), 8, b""
while at < len(code):
    kind = code[at]
    size, at = uint(at + 1)
    end, body = at + size, bytes(code[at : at + size])
    if kind == 2:
        assert uint(at)[0] == 1, "tick must be the only import"
    if kind == 6:
        count, start = uint(at)
        body = leb(count + 1) + bytes(code[start:end]) + b"\x7f\x01\x41" + signed(EVERY) + b"\x0b"
        g = leb(count)
        check = b"\x23" + g + b"\x41\x01\x6b\x24" + g + b"\x23" + g + b"\x45\x04\x40\x41" + signed(EVERY) + b"\x24" + g + b"\x10\x00\x0b"
    if kind == 10:
        body = guarded(at, end, check)
    out += bytes([kind]) + leb(len(body)) + body
    at = end
open(sys.argv[2], "wb").write(out)
