// Persistent in-memory Jpegli encoder + SSIMULACRA2 evaluator helper.
// Protocol (stdin/stdout, one line per command/response):
//   OPTIMIZE <ref_path> <target_score> <prefer_444:0|1> <progressive> <out_path>
//     -> OK <size_bytes> <score> <subsampling> <distance> <attempts>
//     -> ERR <message>
//   QUIT
//     -> exits 0
//
// Keeps the reference image decoded in memory across all encode+evaluate
// attempts for an image, avoiding repeated subprocess startup and disk I/O.

#include <jxl/memory_manager.h>

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <iostream>
#include <sstream>
#include <string>
#include <vector>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

#include "lib/extras/codec.h"
#include "lib/extras/dec/decode.h"
#include "lib/extras/dec/jpegli.h"
#include "lib/extras/enc/jpegli.h"
#include "lib/extras/packed_image.h"
#include "lib/extras/packed_image_convert.h"
#include "lib/jxl/base/span.h"
#include "lib/jxl/base/status.h"
#include "lib/jxl/codec_in_out.h"
#include "tools/file_io.h"
#include "tools/no_memory_manager.h"
#include "tools/ssimulacra2.h"

namespace {

constexpr float kMinDistance = 0.10f;
constexpr float kMaxDistance = 3.00f;

float ClampDistance(float d) {
  return std::max(kMinDistance, std::min(kMaxDistance, d));
}

float InitialDistanceGuess(double target_score) {
  if (target_score >= 92.0) return 0.25f;
  if (target_score >= 90.0) return 0.35f;
  if (target_score >= 88.0) return 0.55f;
  if (target_score >= 86.0) return 0.72f;
  if (target_score >= 84.0) return 0.95f;
  if (target_score >= 80.0) return 1.35f;
  return 1.80f;
}

bool WriteFileBytes(const std::string& path, const std::vector<uint8_t>& data) {
  std::ofstream out(path, std::ios::binary | std::ios::trunc);
  if (!out) return false;
  out.write(reinterpret_cast<const char*>(data.data()),
            static_cast<std::streamsize>(data.size()));
  return out.good();
}

struct EvalResult {
  bool ok = false;
  double score = 0.0;
  float distance = 0.0f;
  std::string subsampling;
  std::vector<uint8_t> jpeg;
  std::string err;
};

EvalResult RunEval(JxlMemoryManager* mm, const jxl::extras::PackedPixelFile& ppf,
                   const jxl::CodecInOut& ref_io, float distance,
                   const std::string& subsampling, int progressive) {
  EvalResult res;
  res.distance = distance;
  res.subsampling = subsampling;

  jxl::extras::JpegSettings settings;
  settings.distance = distance;
  settings.quality = 0.0f;
  settings.chroma_subsampling = subsampling;
  settings.progressive_level = progressive;
  settings.xyb = false;
  settings.optimize_coding = true;
  settings.use_adaptive_quantization = true;

  if (!jxl::extras::EncodeJpeg(ppf, settings, nullptr, &res.jpeg)) {
    res.err = "EncodeJpeg failed";
    return res;
  }

  jxl::extras::PackedPixelFile cand_ppf;
  jxl::extras::JpegDecompressParams dparams;
  dparams.output_data_type = JXL_TYPE_UINT8;
  dparams.force_rgb = true;
  if (!jxl::extras::DecodeJpeg(res.jpeg, dparams, nullptr, &cand_ppf)) {
    res.err = "Decode candidate JPEG failed";
    return res;
  }
  jxl::CodecInOut cand_io{mm};
  if (!jxl::extras::ConvertPackedPixelFileToCodecInOut(cand_ppf, nullptr,
                                                       &cand_io)) {
    res.err = "Convert candidate PPF failed";
    return res;
  }
  auto msssim_or = ComputeSSIMULACRA2(ref_io.Main(), cand_io.Main());
  if (!msssim_or.ok()) {
    res.err = "ComputeSSIMULACRA2 failed";
    return res;
  }
  double score = std::move(msssim_or).value_().Score();
  if (!std::isfinite(score)) {
    res.err = "Non-finite SSIMULACRA2 score";
    return res;
  }
  res.score = score;
  res.ok = true;
  return res;
}

void RunOptimizeFromPPF(JxlMemoryManager* mm,
                        const jxl::extras::PackedPixelFile& ppf,
                        double target_score, bool prefer_444, int progressive,
                        int max_attempts, const std::string& out_path) {
  jxl::CodecInOut ref_io{mm};
  if (!jxl::extras::ConvertPackedPixelFileToCodecInOut(ppf, nullptr, &ref_io)) {
    std::cout << "ERR failed to convert reference PPF to CodecInOut\n"
              << std::flush;
    return;
  }
  if (ref_io.xsize() < 8 || ref_io.ysize() < 8) {
    std::cout << "ERR image smaller than 8x8\n" << std::flush;
    return;
  }

  int attempts = 0;
  bool has_meeting = false;
  EvalResult best_meeting;
  bool has_overall = false;
  EvalResult best_overall;

  auto record = [&](EvalResult&& r) {
    if (!r.ok) return;
    if (r.score >= target_score) {
      if (!has_meeting || r.jpeg.size() < best_meeting.jpeg.size()) {
        best_meeting = std::move(r);
        has_meeting = true;
        if (!has_overall) {
          best_overall = best_meeting;
          has_overall = true;
        }
        return;
      }
    }
    if (!has_overall || r.score > best_overall.score) {
      best_overall = std::move(r);
      has_overall = true;
    }
  };

  auto search_sub = [&](const std::string& sub, int limit) {
    int start = attempts;
    auto can_try = [&]() {
      return attempts < max_attempts && (attempts - start) < limit;
    };

    const double sweet_hi = target_score + 0.35;
    float d_lo = kMinDistance, s_lo = -1e9f;  // lower distance = higher score (passing side)
    float d_hi = kMaxDistance, s_hi = 1e9f;   // higher distance = lower score (failing side)
    bool has_lo = false, has_hi = false;

    auto update_bounds = [&](float d, double s) {
      if (s >= target_score) {
        if (!has_lo || d > d_lo) {
          d_lo = d;
          s_lo = static_cast<float>(s);
          has_lo = true;
        }
      } else {
        if (!has_hi || d < d_hi) {
          d_hi = d;
          s_hi = static_cast<float>(s);
          has_hi = true;
        }
      }
    };

    // Probe 1: smart initial guess.
    float prev_d = InitialDistanceGuess(target_score);
    double prev_s = 0.0;
    bool have_prev = false;
    if (can_try()) {
      attempts++;
      EvalResult r = RunEval(mm, ppf, ref_io, prev_d, sub, progressive);
      if (r.ok) {
        prev_s = r.score;
        have_prev = true;
        update_bounds(prev_d, r.score);
        bool done = (r.score >= target_score && r.score <= sweet_hi);
        record(std::move(r));
        if (done) return;
      }
    }

    // Subsequent probes: secant interpolation aiming slightly above target (+0.08).
    const double aim = target_score + 0.08;
    float last_d = prev_d;
    double last_s = prev_s;
    bool have_two = false;

    for (int step = 0; step < 5 && can_try(); ++step) {
      float next_d;
      if (has_lo && has_hi) {
        double ds = static_cast<double>(s_lo) - static_cast<double>(s_hi);
        if (std::fabs(ds) > 0.05) {
          double t = (aim - s_hi) / ds;
          t = std::max(0.15, std::min(0.85, t));
          next_d = static_cast<float>(d_hi + t * (d_lo - d_hi));
        } else {
          next_d = 0.5f * (d_lo + d_hi);
        }
      } else if (have_two && std::fabs(last_s - prev_s) > 0.05) {
        double slope = (last_s - prev_s) / static_cast<double>(last_d - prev_d);
        double delta = (aim - last_s) / slope;
        delta = std::max(-0.45, std::min(0.45, delta));
        next_d = static_cast<float>(last_d + delta);
      } else if (have_prev) {
        // Empirical slope: ~-10 SSIMULACRA2 pts per +1.0 distance.
        double delta = (aim - prev_s) / -10.0;
        delta = std::max(-0.35, std::min(0.35, delta));
        next_d = static_cast<float>(prev_d + delta);
      } else {
        next_d = 0.55f;
      }

      next_d = std::round(ClampDistance(next_d) * 1000.0f) / 1000.0f;
      if (has_lo && has_hi && std::fabs(d_hi - d_lo) < 0.025f) break;
      if (have_prev && std::fabs(next_d - last_d) < 0.008f) {
        next_d = ClampDistance((last_s >= target_score) ? (last_d + 0.02f)
                                                        : (last_d - 0.02f));
      }

      attempts++;
      EvalResult r = RunEval(mm, ppf, ref_io, next_d, sub, progressive);
      if (!r.ok) continue;

      update_bounds(next_d, r.score);
      prev_d = last_d;
      prev_s = last_s;
      last_d = next_d;
      last_s = r.score;
      have_prev = true;
      have_two = true;

      bool done = (r.score >= target_score && r.score <= sweet_hi);
      record(std::move(r));
      if (done) return;
      if (has_lo && has_hi && std::fabs(d_hi - d_lo) < 0.03f) return;
    }

    if (!has_meeting && can_try()) {
      attempts++;
      record(RunEval(mm, ppf, ref_io, 0.15f, sub, progressive));
    }
  };

  if (prefer_444) {
    search_sub("444", max_attempts);
    if (!has_meeting && attempts < max_attempts) {
      search_sub("420", max_attempts - attempts);
    }
  } else {
    int first = std::max(1, max_attempts / 2);
    search_sub("444", first);
    if (attempts < max_attempts) {
      search_sub("420", max_attempts - attempts);
    }
  }

  if (!has_meeting && !has_overall) {
    std::cout << "ERR no valid JPEG candidate produced\n" << std::flush;
    return;
  }

  const EvalResult& winner = has_meeting ? best_meeting : best_overall;
  if (!WriteFileBytes(out_path, winner.jpeg)) {
    std::cout << "ERR failed to write output JPEG\n" << std::flush;
    return;
  }

  std::printf("OK %zu %.4f %s %.4f %d %d\n", winner.jpeg.size(), winner.score,
              winner.subsampling.c_str(), winner.distance, attempts,
              has_meeting ? 1 : 0);
  std::fflush(stdout);
}

void HandleOptimize(JxlMemoryManager* mm, const std::string& ref_path,
                    double target_score, bool prefer_444, int progressive,
                    int max_attempts, const std::string& out_path) {
  std::vector<uint8_t> ref_bytes;
  if (!jpegxl::tools::ReadFile(ref_path.c_str(), &ref_bytes)) {
    std::cout << "ERR failed to read reference file\n" << std::flush;
    return;
  }

  jxl::extras::PackedPixelFile ppf;
  if (!jxl::extras::DecodeBytes(jxl::Bytes(ref_bytes),
                                jxl::extras::ColorHints(), &ppf)) {
    std::cout << "ERR failed to decode reference PPF\n" << std::flush;
    return;
  }

  RunOptimizeFromPPF(mm, ppf, target_score, prefer_444, progressive,
                     max_attempts, out_path);
}

// Reads raw 16-bit big-endian RGB pixels directly from stdin (no disk I/O, no PPM parse).
void HandleOptimizeRaw(JxlMemoryManager* mm, size_t w, size_t h,
                       double target_score, bool prefer_444, int progressive,
                       int max_attempts, const std::string& out_path) {
  if (w == 0 || h == 0 || w > 32768 || h > 32768) {
    std::cout << "ERR invalid raw dimensions\n" << std::flush;
    return;
  }
  const size_t nbytes = w * h * 6;  // 3 channels * 2 bytes (uint16 BE)
  jxl::extras::PackedPixelFile ppf;
  ppf.info.xsize = static_cast<uint32_t>(w);
  ppf.info.ysize = static_cast<uint32_t>(h);
  ppf.info.num_color_channels = 3;
  ppf.info.bits_per_sample = 16;
  ppf.info.exponent_bits_per_sample = 0;
  ppf.info.alpha_bits = 0;
  ppf.color_encoding.color_space = JXL_COLOR_SPACE_RGB;
  ppf.color_encoding.white_point = JXL_WHITE_POINT_D65;
  ppf.color_encoding.primaries = JXL_PRIMARIES_SRGB;
  ppf.color_encoding.transfer_function = JXL_TRANSFER_FUNCTION_SRGB;
  ppf.color_encoding.rendering_intent = JXL_RENDERING_INTENT_RELATIVE;

  JxlPixelFormat format = {3, JXL_TYPE_UINT16, JXL_BIG_ENDIAN, 0};
  auto frame_or = jxl::extras::PackedFrame::Create(w, h, format);
  if (!frame_or.ok()) {
    std::cout << "ERR failed to allocate raw frame\n" << std::flush;
    return;
  }
  jxl::extras::PackedFrame frame = std::move(frame_or).value_();
  uint8_t* dst = static_cast<uint8_t*>(frame.color.pixels());
  if (!dst || frame.color.pixels_size < nbytes) {
    std::cout << "ERR invalid raw frame buffer\n" << std::flush;
    return;
  }
  std::cin.read(reinterpret_cast<char*>(dst), static_cast<std::streamsize>(nbytes));
  if (static_cast<size_t>(std::cin.gcount()) != nbytes) {
    std::cout << "ERR truncated raw pixel payload\n" << std::flush;
    return;
  }
  ppf.frames.emplace_back(std::move(frame));

  RunOptimizeFromPPF(mm, ppf, target_score, prefer_444, progressive,
                     max_attempts, out_path);
}

// Reads a single possibly-quoted token (handles paths with spaces/Unicode).
bool ReadToken(std::istringstream& iss, std::string& out) {
  iss >> std::ws;
  if (!iss || iss.eof()) return false;
  if (iss.peek() == '"') {
    iss.get();
    out.clear();
    char ch;
    while (iss.get(ch)) {
      if (ch == '\\' && iss.peek() != EOF) {
        iss.get(ch);
        out.push_back(ch);
      } else if (ch == '"') {
        break;
      } else {
        out.push_back(ch);
      }
    }
    return true;
  }
  return static_cast<bool>(iss >> out);
}

}  // namespace

int main() {
#ifdef _WIN32
  _setmode(_fileno(stdin), _O_BINARY);
  _setmode(_fileno(stdout), _O_BINARY);
#endif
  JxlMemoryManager* mm = jpegxl::tools::NoMemoryManager();
  std::string line;
  while (std::getline(std::cin, line)) {
    if (line.empty()) continue;
    std::istringstream iss(line);
    std::string cmd;
    if (!ReadToken(iss, cmd)) continue;
    if (cmd == "QUIT") break;
    if (cmd == "PING") {
      std::cout << "PONG\n" << std::flush;
      continue;
    }
    if (cmd == "OPTIMIZE") {
      std::string ref_path, out_path;
      double target_score = 88.0;
      int prefer_444 = 1;
      int progressive = 2;
      int max_attempts = 32;
      if (!ReadToken(iss, ref_path) || !(iss >> target_score) ||
          !(iss >> prefer_444) || !(iss >> progressive) ||
          !(iss >> max_attempts) || !ReadToken(iss, out_path)) {
        std::cout << "ERR invalid OPTIMIZE args\n" << std::flush;
        continue;
      }
      HandleOptimize(mm, ref_path, target_score, prefer_444 != 0, progressive,
                     max_attempts, out_path);
      continue;
    }
    if (cmd == "OPTIMIZE_RAW") {
      size_t w = 0, h = 0;
      double target_score = 88.0;
      int prefer_444 = 1;
      int progressive = 2;
      int max_attempts = 32;
      std::string out_path;
      if (!(iss >> w) || !(iss >> h) || !(iss >> target_score) ||
          !(iss >> prefer_444) || !(iss >> progressive) ||
          !(iss >> max_attempts) || !ReadToken(iss, out_path)) {
        std::cout << "ERR invalid OPTIMIZE_RAW args\n" << std::flush;
        continue;
      }
      HandleOptimizeRaw(mm, w, h, target_score, prefer_444 != 0, progressive,
                        max_attempts, out_path);
      continue;
    }
    std::cout << "ERR unknown command\n" << std::flush;
  }
  return 0;
}
