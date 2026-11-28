# AMD SEV-SNP: concise reference

Nov 28, 2026

## What it is

<span title="Secure Encrypted Virtualization">SEV</span>-<span title="Secure Nested Paging">SNP</span> (Secure Encrypted Virtualization with Secure Nested Paging) is <span title="Advanced Micro Devices">AMD</span> hardware and firmware that protects a whole <span title="Virtual Machine">VM</span>'s memory and <span title="Central Processing Unit">CPU</span> state from the host, including a malicious hypervisor. It first shipped in EPYC 7003 (Milan) ([<span title="Advanced Micro Devices">AMD</span> <span title="Secure Encrypted Virtualization">SEV</span> page](https://www.amd.com/en/developer/sev.html)).

| Generation | Adds | Source |
| --- | --- | --- |
| <span title="Secure Encrypted Virtualization">SEV</span> | Per-<span title="Virtual Machine">VM</span> memory encryption | [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content) |
| <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Encrypted State, as in SEV-ES">ES</span> (Encrypted State) | Encrypts <span title="Central Processing Unit">CPU</span> registers when the <span title="Virtual Machine">VM</span> exits to the host | [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content) |
| <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Secure Nested Paging">SNP</span> | Memory integrity, stronger attestation, optional hardening | [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content) |

## How it helps

- You can run a workload on someone else's server without trusting their host software with its memory. The host <span title="Basic Input/Output System">BIOS</span>, hypervisor, drivers, management software, <span title="Peripheral Component Interconnect">PCI</span> devices and other <span title="Virtual Machine">VM</span>s are all treated as hostile ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- You still trust the <span title="Advanced Micro Devices">AMD</span> chip, the <span title="Advanced Micro Devices">AMD</span> Secure Processor and its firmware, and your own guest software ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- A remote party can verify the <span title="Virtual Machine">VM</span>'s launch contents, configuration and firmware versions before releasing secrets to it ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).

## What it does and does not do

<span title="Secure Nested Paging">SNP</span>'s core promise: a guest reading its private memory gets the value it last wrote, and others cannot read the plaintext. Source for this table is the [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content) unless noted.

| Threat or property | Covered? | Notes |
| --- | --- | --- |
| Host or other <span title="Virtual Machine">VM</span> reading memory | Yes | Per-<span title="Virtual Machine">VM</span> <span title="Advanced Encryption Standard">AES</span> key; <span title="Direct Memory Access">DMA</span> devices see no plaintext |
| Host reading <span title="Central Processing Unit">CPU</span> registers | Yes | Register state encrypted on <span title="Virtual Machine">VM</span> exit |
| Host corrupting, replaying, aliasing or remapping private pages | Yes | <span title="Reverse Map Table">RMP</span> and page validation |
| Cold-boot reads of <span title="Dynamic Random-Access Memory">DRAM</span> | Yes | Memory is encrypted |
| Firmware rollback | Detectable | Verifier must check <span title="Trusted Computing Base">TCB</span> versions |
| Malicious interrupts, branch predictor poisoning, false <span title="CPU Identification instruction">CPUID</span> | Optional | Must be enabled and used by the guest |
| Availability | No | Host can refuse to run or can kill the <span title="Virtual Machine">VM</span> |
| Physical attacks on a running machine | No | For example <span title="Dynamic Random-Access Memory">DRAM</span> bus manipulation or interposers ([TEE.fail](https://tee.fail/)) |
| Cache, page-access and performance-counter side channels | No | Software must defend itself, e.g. constant-time code |
| Data at rest and in transit | No | Use disk encryption and <span title="Transport Layer Security">TLS</span> |
| Bugs in your guest software | No | The guest is inside the trust boundary ([primer](https://arxiv.org/pdf/2608.04039)) |
| Shared (unencrypted) pages | No | Integrity applies only to private pages |

## Advantages and disadvantages

### Advantages

- Protects a whole <span title="Virtual Machine">VM</span>, not just an application enclave; the guest <span title="Operating System">OS</span> must support <span title="Secure Nested Paging">SNP</span> ([Linux 6.11 coverage](https://www.phoronix.com/news/Linux-6.11-KVM)).
- Removes the host software stack from the trust boundary ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- Adds integrity protection that <span title="Secure Encrypted Virtualization">SEV</span> and <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Encrypted State, as in SEV-ES">ES</span> lack ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- Attestation on demand, at any point in the <span title="Virtual Machine">VM</span>'s life, with caller-supplied data ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- Modest memory overhead: about 3% peak bandwidth and 7% on one benchmark suite ([Technical University of Munich (<span title="Technical University of Munich">TUM</span>) study](https://dse.in.tum.de/wp-content/uploads/2024/11/sigmetrics25summer-CVM-Explained.pdf)).

### Disadvantages

- No availability, physical-attack or general side-channel protection ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)).
- You must trust <span title="Advanced Micro Devices">AMD</span> silicon, firmware and keys ([primer](https://arxiv.org/pdf/2608.04039)).
- Repeated vulnerabilities mean ongoing firmware, microcode and <span title="Basic Input/Output System">BIOS</span> patching (see "What compromises it").
- Real <span title="Input/Output">I/O</span> and exit costs, shown below.
- Live migration needs a Migration Agent ([<span title="Application Binary Interface">ABI</span> spec](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content)). Linux <span title="Kernel-based Virtual Machine">KVM</span> rejects intra-host migration of <span title="Secure Nested Paging">SNP</span> <span title="Virtual Machine">VM</span>s ([<span title="Common Vulnerabilities and Exposures">CVE</span>-2026-72286](https://ratatoskr.run/linux-cve-announce/2026/08/17415778)).

### Measured overhead

From one [<span title="Technical University of Munich">TUM</span> study](https://dse.in.tum.de/wp-content/uploads/2024/11/sigmetrics25summer-CVM-Explained.pdf) on EPYC 9654P (Zen 4), Linux 6.8, <span title="Quick Emulator">QEMU</span> 8.2. Treat as indicative, not as a prediction for your workload.

| Phase | Penalty (vs. normal <span title="Virtual Machine">VM</span>) | Result |
| --- | --- | --- |
| Setup | Enablement work | <span title="Basic Input/Output System">BIOS</span> setting, <span title="Secure Nested Paging">SNP</span>-capable host and guest, attestation checks (engineering effort, not measured) |
| Setup | <span title="Random-Access Memory">RAM</span> reserved for the <span title="Reverse Map Table">RMP</span> | 16 bytes per 4 <span title="Kilobyte">KB</span> page, about 0.4% of covered memory ([<span title="Advanced Micro Devices">AMD</span> authors, <span title="Association for Computing Machinery">ACM</span> Queue](https://queue.acm.org/doi/full/10.1145/3623392)) |
| Startup | Boot time, 8 <span title="Virtual CPU">vCPU</span> / 64 <span title="Gigabyte">GB</span> | 102% longer (231% on Linux 6.9); grows with guest memory size |
| Startup | First-touch allocation of 32 <span title="Gigabyte">GB</span> | 59% longer; later allocations close to normal |
| Runtime | Memory, benchmark suite average | About 7.3% overhead |
| Runtime | <span title="Virtual Machine">VM</span> exit latency | About 240% higher |
| Runtime | <span title="User Datagram Protocol">UDP</span> throughput, low <span title="Central Processing Unit">CPU</span> load | About 75% lower; idle polling recovered it |
| Runtime | <span title="Transmission Control Protocol">TCP</span> throughput, high <span title="Central Processing Unit">CPU</span> load | About 19-21% lower |
| Runtime | Nginx <span title="Hypertext Transfer Protocol Secure">HTTPS</span> | About 10% overhead (4% with idle polling) |
| Runtime | Memcached over <span title="Transport Layer Security">TLS</span> | About 20% overhead (10% with idle polling) |
| Runtime | <span title="Non-Volatile Memory Express (storage interface)">NVMe</span> storage bandwidth | About 4.6% overhead |

Main causes: extra copies through shared bounce buffers, costly <span title="Virtual Machine">VM</span> exits, memory encryption and integrity checks, and first-use page acceptance. Idle polling reduces exit costs but uses more <span title="Central Processing Unit">CPU</span>.

## Features and their role

"Optional" features protect you only if enabled and checked. Unless linked otherwise, rows come from the [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content).

| Feature | Role | If missing or misused |
| --- | --- | --- |
| Memory encryption | Per-<span title="Virtual Machine">VM</span> <span title="Advanced Encryption Standard">AES</span> key; guest marks pages private or shared with the <span title="Page-table bit marking a page encrypted">C-bit</span> | Host reads plaintext of shared pages |
| Encrypted <span title="Virtual Machine Save Area">VMSA</span> | Protects register state | Registers exposed to host |
| <span title="Reverse Map Table">RMP</span> (Reverse Map Table) | One entry per 4 <span title="Kilobyte">KB</span> page records owner and guest address; checked by hardware | Corrupting it bypasses <span title="Secure Nested Paging">SNP</span> access control ([Mior paper](https://xca-attacks.github.io/mior/mior_ccs26.pdf)) |
| Page validation (<span title="CPU instruction a guest uses to validate a memory page">PVALIDATE</span>) | Guest accepts each page; detects remapping | Validating an address twice can allow remapping |
| <span title="Virtual Machine Privilege Level">VMPL</span> 0-3 | Privilege levels inside the guest | Lower levels rely on <span title="Virtual Machine Privilege Level">VMPL</span>0 being correct |
| <span title="Secure VM Service Module">SVSM</span> (service module) | Runs at <span title="Virtual Machine Privilege Level">VMPL</span>0 to provide services such as virtual devices ([spec](https://docs.amd.com/v/u/en-US/58019.pdf)) | Adds code you must trust |
| <span title="Virtual Top of Memory">vTOM</span> | Address boundary separating private and shared memory | Alternative to per-page <span title="Page-table bit marking a page encrypted">C-bit</span> |
| Restricted / Alternate Injection (optional) | Limits or guest-controls interrupt delivery | Host can inject events the guest mishandles |
| Trusted <span title="CPU Identification instruction">CPUID</span> (optional) | Firmware checks <span title="Central Processing Unit">CPU</span> feature values given to the guest | Host can lie about <span title="Central Processing Unit">CPU</span> features |
| <span title="Branch Target Buffer">BTB</span> protection, <span title="Speculation Control (processor register)">SPEC_CTRL</span> (optional) | Guest-controlled speculation defenses | Branch-predictor attacks from outside |
| Attestation report | Signed measurement, policy, <span title="Trusted Computing Base">TCB</span> versions, 512 bits of your data | No way to know what you are talking to |
| <span title="Versioned Chip Endorsement Key">VCEK</span> / <span title="Versioned Loaded Endorsement Key">VLEK</span> | Report signing keys: chip-unique, or <span title="Advanced Micro Devices">AMD</span>-seeded and loaded for a provider ([<span title="Application Binary Interface">ABI</span> spec](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content)) | Verifier must validate the chain to <span title="Advanced Micro Devices">AMD</span> |
| Derived keys | Firmware-derived sealing keys bound to chosen guest and <span title="Trusted Computing Base">TCB</span> attributes | Secrets cannot be tied to <span title="Virtual Machine">VM</span> identity |
| Migration Agent | Guest that enforces migration policy and is trusted with guest state | A weak agent exposes the guest |
| Ciphertext hiding (newer parts) | Stops host software reading <span title="Dynamic Random-Access Memory">DRAM</span> ciphertext | Without it, host software can watch ciphertext change; it does not stop bus interposers ([TEE.fail](https://tee.fail/)) |
| <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Trusted I/O, as in SEV-TIO">TIO</span> (newer parts) | Lets attested <span title="PCI Express">PCIe</span> devices join the trust boundary ([<span title="Advanced Micro Devices">AMD</span>](https://www.amd.com/en/developer/sev.html)) | <span title="Input/Output">I/O</span> goes through shared bounce buffers |

### Guest policy and platform flags a verifier should check

From the [firmware <span title="Application Binary Interface">ABI</span> specification](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content):

| Flag | Why it matters |
| --- | --- |
| DEBUG (policy) | 1 allows debugging, which lets the host read the guest. Require 0 in production |
| <span title="Simultaneous Multithreading">SMT</span> (policy) / SMT_EN (platform) | Policy 0 disallows running with <span title="Simultaneous Multithreading">SMT</span> |
| MIGRATE_MA (policy) | 1 allows a migration agent. Require 0 unless you use one |
| SINGLE_SOCKET (policy) | Restricts the guest to one socket |
| CIPHERTEXT_HIDING_DRAM (policy and platform) | Requires or reports ciphertext hiding |
| PAGE_SWAP_DISABLE (policy) | Blocks page move and swap commands |
| ALIAS_CHECK_COMPLETE (platform) | Reports a memory-alias mitigation check |
| TSME_EN, ECC_EN, RAPL_DIS, TIO_EN (platform) | Report host memory encryption, <span title="Error-Correcting Code">ECC</span>, power-telemetry disable, trusted <span title="Input/Output">I/O</span> |

## What compromises it

Several published attacks break <span title="Secure Nested Paging">SNP</span>'s guarantees, some without physical access. This is a selection, not a complete list; fix status changes, so check <span title="Advanced Micro Devices">AMD</span>'s bulletins for your exact processor.

| Attack or issue | Feature or component abused | Effect | Status as found |
| --- | --- | --- | --- |
| [Mior](https://www.amd.com/en/resources/product-security/bulletin/amd-sb-3059.html), <span title="Common Vulnerabilities and Exposures">CVE</span>-2026-0462 (Nov 2026) | Firmware access control on <span title="Memory-Mapped Input/Output">MMIO</span>; <span title="Reverse Map Table">RMP</span> setup | Guest memory integrity | <span title="Secure Encrypted Virtualization">SEV</span> firmware fixes dated Aug 2026; server <span title="Basic Input/Output System">BIOS</span> packages targeted Dec 2026; embedded Feb 2027 |
| [Incomplete cleanup](https://www.amd.com/en/resources/product-security/bulletin/amd-sb-3061.html), <span title="Common Vulnerabilities and Exposures">CVE</span>-2026-40671 | <span title="CPU instruction that starts or resumes a VM">VMRUN</span> error handling plus a transient side channel | Leaks guest register state | Microcode listed; <span title="Basic Input/Output System">BIOS</span> targeted Nov 2026; embedded 2027 |
| [Fabricked](https://fabricked-attack.github.io/) | Memory routing during <span title="Secure Nested Paging">SNP</span> setup | Read and write of guest memory | See <span title="Advanced Micro Devices">AMD</span> bulletins ([routing issue <span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3034](https://www.amd.com/en/resources/product-security/bulletin/amd-sb-3034.html)) |
| [BreakFAST](https://xca-attacks.github.io/breakfast/), [Staleus](https://xca-attacks.github.io/staleus/) | Infinity Fabric configuration; Secure Processor cache coherency | Break core guarantees | Staleus appears to match [<span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3039](https://www.supermicro.com/en/support/security_AMD-SB-3039), which has mitigations |
| [RMPocalypse](https://rmpocalypse.github.io/) | <span title="Reverse Map Table">RMP</span> initialization | Forged attestation, debug enabled, full loss of confidentiality and integrity | Fix status not checked; see <span title="Advanced Micro Devices">AMD</span> bulletins and <span title="Trusted Computing Base">TCB</span> version |
| [Heracles](https://heracles-attack.github.io/) | Page moves and deterministic encryption | Recovers guest data | Fix status not checked; evaluate ciphertext hiding and page-swap policy |
| [Heckler](https://ahoi-attacks.github.io/heckler/), [WeSee](https://ahoi-attacks.github.io/wesee/) | Host interrupt and <span title="VMM Communication exception">#VC</span> injection | Leaks and code injection | Fix status not checked; review guest kernel patches and injection settings |
| [CacheWarp](https://cachewarpattack.com/), <span title="Common Vulnerabilities and Exposures">CVE</span>-2023-20592 | Cache state reset drops guest writes | Control-flow hijack, privilege escalation | Microcode fix |
| [BadRAM](https://badram.eu/), <span title="Common Vulnerabilities and Exposures">CVE</span>-2024-21944 | <span title="Dual In-line Memory Module">DIMM</span> <span title="Serial Presence Detect (DIMM configuration chip)">SPD</span> chip creates memory aliases | Replay, remapping, forged attestation | Boot-time firmware check (<span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3015) |
| [TEE.fail](https://tee.fail/) | <span title="Double Data Rate memory, fifth generation">DDR5</span> bus interposer, deterministic encryption | Extracts keys, even with ciphertext hiding | No fix planned: physical attacks out of scope |

Three further issues:

| Issue | What is abused | Effect | Action |
| --- | --- | --- | --- |
| EntrySign, <span title="Common Vulnerabilities and Exposures">CVE</span>-2024-56161 ([<span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3019](https://www.amd.com/en/resources/product-security/bulletin/AMD-SB-3019.html)) | Microcode signature check; attacker needs host admin rights | Malicious microcode; loss of guest confidentiality and integrity | Apply <span title="Basic Input/Output System">BIOS</span> and <span title="Secure Encrypted Virtualization">SEV</span> firmware updates; verify <span title="Trusted Computing Base">TCB</span> in the attestation report |
| StackWarp, <span title="Common Vulnerabilities and Exposures">CVE</span>-2025-29943 ([<span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3027](https://www.amd.com/en/resources/product-security/bulletin/AMD-SB-3027.html), [paper](https://www.usenix.org/conference/usenixsecurity26/presentation/zhang-ruiyi)) | <span title="Central Processing Unit">CPU</span> stack engine, from the sibling <span title="Simultaneous Multithreading">SMT</span> thread | Corrupts the guest stack pointer; breaks integrity. <span title="Advanced Micro Devices">AMD</span> rates it low severity | Apply microcode or <span title="Basic Input/Output System">BIOS</span> fix; consider requiring <span title="Simultaneous Multithreading">SMT</span> off |
| <span title="CPU instruction that returns a random seed value">RDSEED</span> failure, <span title="Common Vulnerabilities and Exposures">CVE</span>-2025-62626 ([<span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-7055](https://www.amd.com/en/resources/product-security/bulletin/amd-sb-7055.html)) | 16-bit and 32-bit <span title="CPU instruction that returns a random seed value">RDSEED</span> on Zen 5 | Returns 0 while reporting success; weak randomness | Apply microcode fix; the 64-bit form is unaffected |

<span title="Advanced Micro Devices">AMD</span> also fixed a batch of other <span title="Secure Nested Paging">SNP</span> firmware and <span title="Reverse Map Table">RMP</span> flaws in [February 2026](https://www.amd.com/en/resources/product-security/bulletin/amd-sb-3023.html), including a firmware downgrade issue (<span title="Common Vulnerabilities and Exposures">CVE</span>-2025-52536).

Research behind this document was bounded: the <span title="Application Binary Interface">ABI</span> specification was read only in part, and some links rest on search excerpts. Open the source before relying on a row for a security decision.

## Using it: attestation and other notes

<span title="Secure Nested Paging">SNP</span> only helps if a verifier checks the report before releasing secrets. A typical flow:

1. The verifier sends a nonce; the guest puts it, or a hash including it and a public key, in REPORT_DATA.
2. The guest asks the <span title="Advanced Micro Devices">AMD</span> Secure Processor for a report over an encrypted channel ([formal analysis](https://arxiv.org/pdf/2403.10296)).
3. The verifier checks the signature chain: <span title="Versioned Chip Endorsement Key">VCEK</span> or <span title="Versioned Loaded Endorsement Key">VLEK</span>, then <span title="AMD SEV Key">ASK</span>, then <span title="AMD Root Key">ARK</span> ([primer](https://arxiv.org/pdf/2608.04039)). Certificates come from <span title="Advanced Micro Devices">AMD</span>'s Key Distribution Service ([<span title="Key Distribution Service">KDS</span> spec](https://docs.amd.com/v/u/en-US/57230)).
4. It checks revocation, <span title="Trusted Computing Base">TCB</span> minimums, policy flags, platform flags, <span title="Virtual Machine Privilege Level">VMPL</span> and MEASUREMENT against expected values ([<span title="Application Binary Interface">ABI</span> spec](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content)).
5. Only then does it release secrets, bound to the attested public key.

Other points:

- **HOST_DATA comes from the hypervisor.** Do not trust it unless you check it against an expected value ([<span title="Application Binary Interface">ABI</span> spec](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content)).
- **MEASUREMENT covers launch state only.** Extend trust to disk and later code yourself, for example with measured boot and disk encryption ([<span title="Virtual Trusted Platform Module">vTPM</span> paper](https://arxiv.org/pdf/2303.16463)).
- **Software:** mainline Linux gained <span title="Kernel-based Virtual Machine">KVM</span> host support for <span title="Secure Nested Paging">SNP</span> guests in 6.11 ([Phoronix](https://www.phoronix.com/news/Linux-6.11-KVM)).
- **Go tooling:** [go-sev-guest](https://github.com/google/go-sev-guest) provides report types and verification support.
- **Firmware updates:** cloud tenants can confirm fixes through the <span title="Trusted Computing Base">TCB</span> version in the report ([Google bulletins](https://docs.cloud.google.com/confidential-computing/confidential-vm/docs/security-bulletins)).
- **Specifications:** <span title="Advanced Micro Devices">AMD</span> lists current documents on its [<span title="Secure Encrypted Virtualization">SEV</span> page](https://www.amd.com/en/developer/sev.html).

### Certificate and key operations

Design guidance, apart from the linked facts:

- **<span title="Trusted Computing Base">TCB</span> updates change the <span title="Versioned Chip Endorsement Key">VCEK</span>.** It is derived per chip and <span title="Trusted Computing Base">TCB</span> version ([white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content)). Plan to fetch new certificates around firmware rollouts.
- **Sealed secrets must survive updates.** Derived keys can be bound to <span title="Trusted Computing Base">TCB</span> attributes, so test unsealing across an upgrade and a rollback before relying on it.
- **Decide the minimum <span title="Trusted Computing Base">TCB</span> policy.** Raise it after fixes, in step with the fleet rollout, so that healthy guests are not rejected.
- **<span title="Advanced Micro Devices">AMD</span>'s Key Distribution Service is a dependency** ([<span title="Key Distribution Service">KDS</span> spec](https://docs.amd.com/v/u/en-US/57230)). Cache <span title="Versioned Chip Endorsement Key">VCEK</span> certificates, the <span title="AMD SEV Key">ASK</span>/<span title="AMD Root Key">ARK</span> chain and revocation lists.
- **Define behaviour when <span title="Key Distribution Service">KDS</span> is unreachable.** Set how long cached revocation data stays acceptable, and whether verification then fails closed.

## Acronyms

Definitions follow the [<span title="Advanced Micro Devices">AMD</span> white paper](https://docs.amd.com/api/khub/documents/~uAtQszeypAVVEk_B91Ojg/content), [<span title="Application Binary Interface">ABI</span> specification](https://docs.amd.com/api/khub/documents/NJQrpYY7KZGtlxDEdBGtzA/content) and standard usage.

| Acronym or short form | Meaning |
| --- | --- |
| ABI | Application Binary Interface |
| ACM | Association for Computing Machinery |
| AES | Advanced Encryption Standard |
| AMD | Advanced Micro Devices |
| AMD-SP | <span title="Advanced Micro Devices">AMD</span> Secure Processor |
| APIC | Advanced Programmable Interrupt Controller |
| ARK | <span title="Advanced Micro Devices">AMD</span> Root Key |
| ASID | Address Space Identifier |
| ASK | <span title="Advanced Micro Devices">AMD</span> <span title="Secure Encrypted Virtualization">SEV</span> Key |
| ASP | <span title="Advanced Micro Devices">AMD</span> Secure Processor (same as <span title="AMD Secure Processor">AMD-SP</span>) |
| AVIC | Advanced Virtual Interrupt Controller |
| BIOS | Basic Input/Output System |
| BTB | Branch Target Buffer |
| C-bit | Page-table bit marking a page encrypted |
| CEK | Chip Endorsement Key |
| CPU | Central Processing Unit |
| CPUID | <span title="Central Processing Unit">CPU</span> Identification instruction |
| CVE | Common Vulnerabilities and Exposures |
| CVM | Confidential Virtual Machine |
| CVSS | Common Vulnerability Scoring System |
| CWE | Common Weakness Enumeration |
| CXL | Compute Express Link |
| DDR / DDR5 | Double Data Rate memory / its fifth generation |
| DIMM | Dual In-line Memory Module |
| DIS (flag suffix) | Disabled, as in RAPL_DIS |
| DMA | Direct Memory Access |
| DRAM | Dynamic Random-Access Memory |
| ECC | Error-Correcting Code |
| ECDSA | Elliptic Curve Digital Signature Algorithm |
| EN (flag suffix) | Enabled, as in SMT_EN |
| EPYC | <span title="Advanced Micro Devices">AMD</span>'s server processor brand (not an acronym) |
| ES | Encrypted State, as in <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Encrypted State, as in SEV-ES">ES</span> |
| GB / KB | Gigabyte / kilobyte |
| GCM | Galois/Counter Mode |
| GHCB | Guest-Hypervisor Communication Block |
| GPA | Guest Physical Address |
| #HV | Hypervisor Injection exception |
| HTTPS | Hypertext Transfer Protocol Secure |
| I/O | Input/Output |
| IBRS | Indirect Branch Restricted Speculation |
| IDB | Identity Block |
| IOMMU | Input/Output Memory Management Unit |
| KDS | Key Distribution Service |
| KVM | Kernel-based Virtual Machine |
| MA | Migration Agent |
| MMIO | Memory-Mapped Input/Output |
| MSR | Model-Specific Register |
| NVMe | Non-Volatile Memory Express (storage interface) |
| OEK | Offline Encryption Key |
| OEM | Original Equipment Manufacturer |
| OS | Operating System |
| OVMF | Open Virtual Machine Firmware |
| PCI | Peripheral Component Interconnect |
| PCIe | <span title="Peripheral Component Interconnect">PCI</span> Express |
| PCI-SIG | <span title="Peripheral Component Interconnect">PCI</span> Special Interest Group |
| PI | Platform Initialization (<span title="Advanced Micro Devices">AMD</span> firmware package) |
| PSP | Platform Security Processor (older name for <span title="AMD Secure Processor">AMD-SP</span>) |
| PVALIDATE | <span title="Central Processing Unit">CPU</span> instruction a guest uses to validate a memory page |
| QEMU | Quick Emulator |
| RAM | Random-Access Memory |
| RAPL | Running Average Power Limit |
| RDSEED | <span title="Central Processing Unit">CPU</span> instruction that returns a random seed value |
| RMP | Reverse Map Table |
| SB | Security Bulletin, as in <span title="Advanced Micro Devices">AMD</span>-<span title="Security Bulletin, as in AMD-SB-3059">SB</span>-3059 |
| SEV | Secure Encrypted Virtualization |
| SMT | Simultaneous Multithreading |
| SNP | Secure Nested Paging |
| SPD | Serial Presence Detect (<span title="Dual In-line Memory Module">DIMM</span> configuration chip) |
| SPEC_CTRL | Speculation Control (processor register) |
| SVSM | Secure <span title="Virtual Machine">VM</span> Service Module |
| TCB | Trusted Computing Base |
| TCP | Transmission Control Protocol |
| TDISP | <span title="Trusted Execution Environment">TEE</span> Device Interface Security Protocol |
| TEE | Trusted Execution Environment |
| TIO | Trusted <span title="Input/Output">I/O</span>, as in <span title="Secure Encrypted Virtualization">SEV</span>-<span title="Trusted I/O, as in SEV-TIO">TIO</span> |
| TLB | Translation Lookaside Buffer |
| TLS | Transport Layer Security |
| TPM | Trusted Platform Module |
| TSME | Transparent Secure Memory Encryption |
| TUM | Technical University of Munich |
| UDP | User Datagram Protocol |
| #VC | <span title="Virtual Machine Monitor (hypervisor)">VMM</span> Communication exception |
| VCEK | Versioned Chip Endorsement Key |
| vCPU | Virtual <span title="Central Processing Unit">CPU</span> |
| VLEK | Versioned Loaded Endorsement Key |
| VM | Virtual Machine |
| VMM | Virtual Machine Monitor (hypervisor) |
| VMPCK | <span title="Virtual Machine">VM</span> Platform Communication Key |
| VMPL | Virtual Machine Privilege Level |
| VMRK | <span title="Virtual Machine">VM</span> Root Key |
| VMRUN | <span title="Central Processing Unit">CPU</span> instruction that starts or resumes a <span title="Virtual Machine">VM</span> |
| VMSA | Virtual Machine Save Area |
| vTOM | Virtual Top of Memory |
| vTPM | Virtual Trusted Platform Module |
| XEX | <span title="Exclusive OR">XOR</span>-Encrypt-<span title="Exclusive OR">XOR</span> (encryption mode) |
| XOR | Exclusive OR |
| XTS | <span title="XOR-Encrypt-XOR (encryption mode)">XEX</span>-based tweaked-codebook mode with ciphertext stealing |

Names in capitals with underscores, such as REPORT_DATA or HOST_DATA, are field and flag names from the firmware specification, not acronyms.
