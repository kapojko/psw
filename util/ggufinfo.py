"""Minimal GGUF header reader (no numpy): metadata + tensor inventory.

Usage: python util/ggufinfo.py <file.gguf> [--full]

Prints architecture/quant metadata, tensor-type histogram, parameter counts and,
for each model, whether MTP/NextN or DFlash draft tensors are present.
"""

import struct
import sys
from collections import Counter, defaultdict

T_U8, T_I8, T_U16, T_I16, T_U32, T_I32, T_F32, T_BOOL, T_STR, T_ARR, T_U64, T_I64, T_F64 = range(13)

SCALARS = {
    T_U8: "<B", T_I8: "<b", T_U16: "<H", T_I16: "<h", T_U32: "<I", T_I32: "<i",
    T_F32: "<f", T_BOOL: "<B", T_U64: "<Q", T_I64: "<q", T_F64: "<d",
}

GGML_TYPES = {
    0: "F32", 1: "F16", 2: "Q4_0", 3: "Q4_1", 6: "Q5_0", 7: "Q5_1", 8: "Q8_0", 9: "Q8_1",
    10: "Q2_K", 11: "Q3_K", 12: "Q4_K", 13: "Q5_K", 14: "Q6_K", 15: "Q8_K",
    16: "IQ2_XXS", 17: "IQ2_XS", 18: "IQ3_XXS", 19: "IQ1_S", 20: "IQ4_NL", 21: "IQ3_S",
    22: "IQ2_S", 23: "IQ4_XS", 24: "I8", 25: "I16", 26: "I32", 27: "I64", 28: "F64",
    29: "IQ1_M", 30: "BF16", 34: "TQ1_0", 35: "TQ2_0", 39: "MXFP4",
}
# Prism/fork types
for t, name in ((40, "PTQ1_0"), (41, "PQ2_0"), (42, "PQ2_0M"), (43, "Q2_0")):
    GGML_TYPES[t] = name

# bytes per block / block size, for the types we care about
BPB = {
    "F32": (4, 1), "F16": (2, 1), "BF16": (2, 1), "Q8_0": (34, 32), "Q4_K": (144, 256),
    "Q5_K": (176, 256), "Q6_K": (210, 256), "Q4_0": (18, 32), "Q2_K": (84, 256),
    "PTQ1_0": (32, 128), "PQ2_0": (36, 128), "PQ2_0M": (36, 128), "Q2_0": (36, 128),
}


class Reader:
    def __init__(self, f):
        self.f = f

    def bytes(self, n):
        b = self.f.read(n)
        if len(b) != n:
            raise EOFError
        return b

    def unpack(self, fmt):
        return struct.unpack(fmt, self.bytes(struct.calcsize(fmt)))[0]

    def string(self):
        return self.bytes(self.unpack("<Q")).decode("utf-8", "replace")

    def value(self, t):
        if t in SCALARS:
            return self.unpack(SCALARS[t])
        if t == T_STR:
            return self.string()
        if t == T_ARR:
            it, n = self.unpack("<I"), self.unpack("<Q")
            vals = [self.value(it) for _ in range(n)]
            return vals
        raise ValueError(f"bad type {t}")


def main(path, full=False):
    with open(path, "rb") as f:
        r = Reader(f)
        magic = r.bytes(4)
        if magic != b"GGUF":
            print(f"{path}: not a GGUF ({magic!r})")
            return 1
        version = r.unpack("<I")
        n_tensors = r.unpack("<Q")
        n_kv = r.unpack("<Q")
        kv = {}
        for _ in range(n_kv):
            k = r.string()
            kv[k] = r.value(r.unpack("<I"))
        tensors = []
        for _ in range(n_tensors):
            name = r.string()
            nd = r.unpack("<I")
            dims = [r.unpack("<Q") for _ in range(nd)]
            ttype = r.unpack("<I")
            r.unpack("<Q")  # offset
            tensors.append((name, dims, ttype))
        magic_data_start = f.tell()

    arch = kv.get("general.architecture", "?")
    print(f"== {path.split(chr(92))[-1]}")
    print(f"   gguf v{version}  arch={arch}  name={kv.get('general.name','?')}")
    for k in ("general.size_label", "general.file_type", "general.parameter_count",
              f"{arch}.block_count", f"{arch}.context_length", f"{arch}.embedding_length",
              f"{arch}.expert_count", f"{arch}.expert_used_count", f"{arch}.attention.head_count",
              f"{arch}.attention.head_count_kv", f"{arch}.nextn_predict_layers",
              f"{arch}.dflash.block_size", "general.quantization_version"):
        if k in kv:
            v = kv[k]
            if isinstance(v, list) and len(v) > 8:
                v = f"[{v[:8]}... len={len(v)}]"
            print(f"   {k} = {v}")
    extra = [k for k in kv if any(s in k.lower() for s in ("nextn", "mtp", "dflash", "draft", "specul"))]
    if extra:
        print("   draft-related keys: " + ", ".join(f"{k}={kv[k] if not isinstance(kv[k], list) else '[...]'}" for k in extra))

    types = Counter()
    params = defaultdict(int)
    groups = defaultdict(int)
    for name, dims, ttype in tensors:
        t = GGML_TYPES.get(ttype, f"type{ttype}")
        n = 1
        for d in dims:
            n *= d
        types[t] += 1
        params[t] += n
        groups[name.split(".")[0]] += 1

    total = sum(params.values())
    print(f"   tensors={len(tensors)}  params={total/1e9:.3f}B")
    print("   by type:")
    for t, n in types.most_common():
        bpw = 0.0
        if t in BPB:
            bb, bs = BPB[t]
            bpw = bb * 8 / bs
        print(f"     {t:<8} tensors={n:<5} params={params[t]/1e9:8.4f}B  ~{bpw:.2f} bpw")
    print("   tensor groups: " + ", ".join(f"{g}:{c}" for g, c in sorted(groups.items())))

    mtp = [t for t in tensors if "nextn" in t[0]]
    dflash = [t for t in tensors if "dflash" in t[0] or t[0].startswith(("selector_", "attn_conv", "ffn_conv"))]
    print(f"   MTP/NextN tensors: {len(mtp)}")
    print(f"   DFlash tensors:    {len(dflash)}")
    if full:
        for name, dims, ttype in tensors:
            print(f"     {name:<60} {dims} {GGML_TYPES.get(ttype,ttype)}")
    return 0


if __name__ == "__main__":
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    if not args:
        print(__doc__)
        raise SystemExit(2)
    raise SystemExit(main(args[0], "--full" in sys.argv))
