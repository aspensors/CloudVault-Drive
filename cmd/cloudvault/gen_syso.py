#!/usr/bin/env python3
"""Generate a deterministic Windows x86_64 COFF .syso embedding app.manifest (RT_MANIFEST=24, ID=1)."""
import pathlib
import struct

ROOT = pathlib.Path(__file__).resolve().parent
MANIFEST_PATH = ROOT / "app.manifest"
OUT_PATH = ROOT / "rsrc_windows_amd64.syso"

IMAGE_FILE_MACHINE_AMD64 = 0x8664
IMAGE_SCN_CNT_INITIALIZED_DATA = 0x00000040
IMAGE_SCN_MEM_READ = 0x40000000
IMAGE_REL_AMD64_ADDR32NB = 0x0003  # RVA relocation in COFF object

RT_MANIFEST = 24
MANIFEST_ID = 1
LANG_US = 1033


def build_coff(manifest_bytes: bytes) -> bytes:
    # Layout of .rsrc section:
    #   0x00: root dir (16B) + 1 entry (8B) -> type RT_MANIFEST -> offset 0x18
    #   0x18: type dir (16B) + 1 entry (8B) -> id MANIFEST_ID   -> offset 0x30
    #   0x30: lang dir (16B) + 1 entry (8B) -> lang LANG_US     -> offset 0x48
    #   0x48: IMAGE_RESOURCE_DATA_ENTRY (16B): DataRVA(reloc!), Size, CodePage, Reserved
    #   0x58: raw manifest bytes (padded to 8-byte alignment)
    def rsrc_dir(n_id_entries: int) -> bytes:
        return struct.pack("<IIHHHH", 0, 0, 0, 0, 0, n_id_entries)

    def rsrc_entry(name_or_id: int, offset_to_data: int, is_dir: bool) -> bytes:
        if is_dir:
            offset_to_data |= 0x80000000
        return struct.pack("<II", name_or_id, offset_to_data)

    rsrc = bytearray()
    # Level 1: root -> RT_MANIFEST subdir at 0x18
    rsrc += rsrc_dir(1)
    rsrc += rsrc_entry(RT_MANIFEST, 0x18, True)
    # Level 2: type -> MANIFEST_ID subdir at 0x30
    rsrc += rsrc_dir(1)
    rsrc += rsrc_entry(MANIFEST_ID, 0x30, True)
    # Level 3: lang -> data entry at 0x48
    rsrc += rsrc_dir(1)
    rsrc += rsrc_entry(LANG_US, 0x48, False)
    # Data entry: DataRVA points to 0x58 via ADDR32NB relocation relative to .rsrc
    data_rva_offset = len(rsrc)
    rsrc += struct.pack("<IIII", 0x58, len(manifest_bytes), 0, 0)
    assert data_rva_offset == 0x48 and len(rsrc) == 0x58
    rsrc += manifest_bytes
    while len(rsrc) % 8 != 0:
        rsrc += b"\x00"

    # COFF headers:
    #   0x00: IMAGE_FILE_HEADER (20B)
    #   0x14: IMAGE_SECTION_HEADER (.rsrc, 40B)
    #   0x3C: .rsrc raw data
    #   reloc_off: 1 IMAGE_RELOCATION (10B) -> virtual addr 0x48, sym index 0 (.rsrc), type ADDR32NB
    #   sym_off:   1 IMAGE_SYMBOL (18B) for .rsrc section + 4B empty string table size
    sec_data_off = 20 + 40
    reloc_off = sec_data_off + len(rsrc)
    sym_off = reloc_off + 10

    file_hdr = struct.pack(
        "<HHIIIHH",
        IMAGE_FILE_MACHINE_AMD64,
        1,          # NumberOfSections
        0,          # TimeDateStamp (deterministic)
        sym_off,    # PointerToSymbolTable
        1,          # NumberOfSymbols
        0,          # SizeOfOptionalHeader
        0,          # Characteristics
    )
    sec_hdr = struct.pack(
        "<8sIIIIIIHHI",
        b".rsrc\x00\x00\x00",
        0,                    # VirtualSize (0 in COFF obj)
        0,                    # VirtualAddress
        len(rsrc),            # SizeOfRawData
        sec_data_off,         # PointerToRawData
        reloc_off,            # PointerToRelocations
        0,                    # PointerToLinenumbers
        1,                    # NumberOfRelocations
        0,                    # NumberOfLinenumbers
        IMAGE_SCN_CNT_INITIALIZED_DATA | IMAGE_SCN_MEM_READ,
    )
    reloc = struct.pack("<IIH", data_rva_offset, 0, IMAGE_REL_AMD64_ADDR32NB)
    sym = struct.pack("<8sIHHBB", b".rsrc\x00\x00\x00", 0, 1, 0, 3, 0)  # IMAGE_SYM_CLASS_STATIC=3
    strtab = struct.pack("<I", 4)
    return file_hdr + sec_hdr + bytes(rsrc) + reloc + sym + strtab


def main() -> None:
    manifest = MANIFEST_PATH.read_bytes().replace(b"\r\n", b"\n")
    out = build_coff(manifest)
    OUT_PATH.write_bytes(out)
    print(f"Wrote {OUT_PATH.name}: {len(out)} bytes (manifest {len(manifest)} bytes)")


if __name__ == "__main__":
    main()
