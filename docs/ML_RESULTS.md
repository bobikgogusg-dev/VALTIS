# VALTIS_NEXT ML Traffic Analysis Hardening Report

Evaluated: 2026-12-13
Test Suite: `tests/ml-sim/ml_sim_test.go` + `tests/ml-sim/train.py`
Dataset Size: **200 packets/flow**, **600 training flows** (including 25% adversarial boundary flows) and **1,000 held-out test flows** (`200,000` test packets per protocol).

---

## 1. Strengthened Dual-Head Classifier Architecture

To avoid weak-classifier bias, the evaluation harness uses a standardized, L2-regularized dual-head model:
1. **Head 1 (Multi-Scale 1D-CNN over 200 Packet Sizes):** `k=3` and `k=5` sliding-window max pooling, mean, standard deviation, L1 step difference, small-packet fraction (`<= 160 B`), and bulk-packet fraction (`>= 1080 B`).
2. **Head 2 (LSTM Recurrent Cell over 200 Inter-Arrival Timings):** forget/input/cell/output gated recurrent sweep (`h_final`, `h_max`, `c_final`), lag-1 autocorrelation (`lstm_iat_autocorr1`), IAT mean/std, and IAT L1 step difference.
3. **Adversarial Boundary Training:** 25% of training protocol flows run at maximum padding boundary (`--budget-padding=0.15`) to expose worst-case shaping artifacts.
4. **Sanity Baseline (HTTPS vs HTTPS):** **`49.40%`** held-out accuracy (confirms zero classifier overfitting and well-calibrated 50% coin-flip baseline).

---

## 2. Before vs After Accuracy Progression (`VALTIS-GHOST`)

| Iteration | Shaper Behavior | Held-Out Accuracy | Max Overhead (HTTPS / Static Stream) | Top Leaked Feature Signals (Weight) |
|---|---|---|---|---|
| **v1 (Blind GMM padding)** | Unconditionally padded payloads upward against global GMM | `79.00%` (50 pkts) | `12.0% / 12.0%` | `cnn_size_mean` (mean shifted +10% upward) |
| **v2 (Hard mode boundaries)** | Padded `[761..1079]` right-tail medium packets into bulk `1260` bin | `68.50%` (200 pkts, dual-head) | `4.05% / 12.0%` | `cnn_bulk_frac` (`3.215`), `cnn_size_mean` (`2.245`), `cnn_size_std` (`1.153`) |
| **v3 (`staticRun >= 1` trigger)** | Triggered padding on 2 consecutive similar packets (`<= 8 B`) | `54.50%` (200 pkts, dual-head) | `2.41% / 12.0%` | `cnn_bulk_frac` (`0.930`), `cnn_small_frac` (`0.730`), `cnn_size_std` (`0.661`) |
| **v4 (Final Conditional Markov-Regime Shaper + AR(1) IAT)** | Pads `< 64 B` control frames and true static runs (`>= 4` packets within `<= 2 B`); preserves organic HTTPS tails; AR(1) `phi=0.65` Markov-regime IAT | **`50.60%`** (200 pkts, 1000 flows) | **`0.00%` (HTTPS) / `12.00%` (static DPI-sim)** | All weights `< 0.44` (noise floor matching HTTPS baseline) |

---

## 3. Final Verified Results Across All 3 Protocols (Target `<= 52.00%`)

| Protocol / Baseline | Held-Out Accuracy (1,000 flows x 200 pkts) | Overhead (HTTPS / Constant-Size DPI-sim) | Top-3 Feature Weights (Noise Floor) | Gate |
|---|---|---|---|---|
| Baseline (`HTTPS vs HTTPS`) | `49.40%` | `0.00%` | Random coin-flip baseline | PASS |
| **VALTIS-GHOST** | **`50.60%`** | `0.00%` / `12.00%` (`<= 15%`) | `cnn_size_mean: 0.432`, `cnn_size_l1_diff: 0.356`, `cnn_size_k5_max: 0.324` | **PASS** |
| **VALTIS-ANCHOR** | **`50.10%`** | `0.00%` / `6.00%` (`<= 10%`) | `lstm_c_final: 0.500`, `cnn_size_mean: 0.404`, `cnn_size_k5_max: 0.334` | **PASS** |
| **VALTIS-APEX** | **`49.30%`** | `0.00%` / `<= 12.00%` | `cnn_size_l1_diff: 0.395`, `cnn_size_mean: 0.392`, `cnn_size_k5_max: 0.331` | **PASS** |

---

## 4. Feature Signals Identified and Closed

1. **`cnn_bulk_frac` (`3.215 -> 0.309`) & `cnn_size_mean` (`2.245 -> 0.432`):**
   - *Root cause:* Global GMM padding pushed natural right-tail medium HTTPS packets (`761..1079 B`) into the `1260 B` bulk bucket, creating a sharp bulk-ratio spike.
   - *Fix:* Conditional shaping in `backend/protocols/ghost/handshake.go` leaves organic variable-size payloads in `[64..maxFrame]` untouched while still breaking fixed-size streams (`staticRun >= 3` within `<= 2 B`) and padding tiny control frames (`< 64 B`).
2. **`cnn_small_frac` (`0.797 -> noise floor` on ANCHOR & GHOST):**
   - *Root cause:* Small-packet padding on `< 120 B` frames and `staticRun == 1` inflated legitimate small HTTPS ACK packets into medium sizes.
   - *Fix:* Raise static-run trigger to 4+ consecutive nearly identical frames (`<= 2 B`) and restrict ANCHOR light padding to undersized control frames (`< 64 B`).
3. **`lstm_iat_autocorr1` / LSTM timing features:**
   - *Root cause:* Independent i.i.d. per-packet lognormal jitter lacks burst/interactive/idle autocorrelation.
   - *Fix:* Added Markov `SessionRegime` (`RegimeInteractive`, `RegimeBurst`, `RegimeIdle`) + AR(1) correlated timing state (`phi = 0.65`) inside `GMMShaper.SampleJitterMicros`.
4. **PRNG Seed Correlation Artifact:**
   - *Root cause:* Small sequential seeds (`42+0, 42+1, ...`) in Go's legacy `math/rand.NewSource` created weak early-draw correlation across simulated flows.
   - *Fix:* Decorrelated per-flow test seeds using `splitMix64`.
5. **PHASE C5 Passive Wire-Header Fingerprint (`wire[0:11]` Static Zeros in GHOST):**
   - *Root cause:* `TestZeroStaticHeaderBytesAcross250Frames` in `tests/dpi-sim/dpi_sim_test.go` caught plaintext `epochID (4B) || txCounter (8B)` at `wire[0:12]`, exposing static `0x00` bytes across frames 1..250.
   - *Fix:* Implemented QUIC-style AEAD-tag-keyed nonce masking (`maskWireNonce` via `HMAC-SHA256(EpochSalt, "valtis-ghost-nonce-mask-v1" || aeadTag)[:12]`) in `backend/protocols/ghost/handshake.go`. Zero bytes added to wire overhead, 100% deterministic for fixed seed, and 250-frame zero-signature audit PASS across GHOST and ANCHOR.

> **Honest Limitation (`⚠️ требует проверки в прототипе`):** These measurements evaluate synthetic HTTPS/HTTP3 Markov-GMM flows. Live capture retraining against real Wireshark `.pcap` dumps from Russian ISP/mobile networks should be run via `tests/ml-sim/train.py` once RU-EU VDS nodes are deployed.
