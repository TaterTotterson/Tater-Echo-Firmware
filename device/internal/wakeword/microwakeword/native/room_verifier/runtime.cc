#include "verifier_api.h"

#include <algorithm>
#include <array>
#include <cmath>
#include <cstring>
#include <memory>
#include <vector>

#include "tensorflow/lite/micro/micro_interpreter.h"
#include "tensorflow/lite/micro/micro_mutable_op_resolver.h"

namespace {
using namespace tater_verifier;
constexpr std::size_t kArenaBytes = 160 * 1024;
constexpr int kFramesPerChunk = 17;

bool matches(const TfLiteTensor* tensor, int frames, int channels) {
    return tensor && tensor->type == kTfLiteInt8 && tensor->bytes == std::size_t(frames * channels)
        && tensor->dims && tensor->dims->size == 4 && tensor->dims->data[0] == 1
        && tensor->dims->data[1] == frames && tensor->dims->data[2] == 1 && tensor->dims->data[3] == channels;
}

struct RoomVerifier {
    std::vector<uint8_t> acoustic;
    std::array<int8_t, kAdaptationBlobBytes> adapter;
    Profile profile;
    alignas(16) std::array<uint8_t, kArenaBytes> arena;
    std::array<float, kMfccValues> coefficients;
    std::array<int8_t, kPhoneFrames * kPdfCount> logits;
    std::array<float, kPhoneCount * (kPhoneFrames + 1)> workspace;
    tflite::MicroMutableOpResolver<3> resolver;
    std::unique_ptr<tflite::MicroInterpreter> interpreter;
    TfLiteTensor* features = nullptr;
    TfLiteTensor* adaptation = nullptr;
    TfLiteTensor* output = nullptr;

    bool open() {
        const auto* model = tflite::GetModel(acoustic.data());
        if (model->version() != TFLITE_SCHEMA_VERSION ||
            resolver.AddConv2D() != kTfLiteOk ||
            resolver.AddAdd() != kTfLiteOk ||
            resolver.AddRelu() != kTfLiteOk) return false;
        interpreter = std::make_unique<tflite::MicroInterpreter>(model, resolver, arena.data(), arena.size());
        if (interpreter->AllocateTensors() != kTfLiteOk) return false;
        features = interpreter->input(0);
        adaptation = interpreter->input(1);
        if (matches(features, 1, kAdaptationChunkBytes)) std::swap(features, adaptation);
        output = interpreter->output(0);
        return matches(features, 76, 40) && matches(adaptation, 1, kAdaptationChunkBytes)
            && matches(output, kFramesPerChunk, kPdfCount);
    }

    bool score(const int16_t* pcm, double* result) {
        tater_mfcc(pcm, coefficients.data());
        for (int chunk = 0; chunk < kInputChunks; ++chunk) {
            tater_make_chunk(coefficients.data(), chunk, features->data.int8, adaptation->data.int8, adapter.data());
            if (interpreter->Invoke() != kTfLiteOk) return false;
            const int first = chunk * kFramesPerChunk;
            const int frames = std::min(kFramesPerChunk, kPhoneFrames - first);
            std::memcpy(logits.data() + first * kPdfCount, output->data.int8, frames * kPdfCount);
        }
        *result = tater_phone_score_with_workspace(profile, logits.data(), output->params.scale,
                                                   nullptr, workspace.data());
        return std::isfinite(*result);
    }
};
}  // namespace

void* tater_mww_room_create(const uint8_t* acoustic, size_t acoustic_size,
                           const uint8_t* adapter, size_t adapter_size,
                           const tater_mww_room_profile* profile, size_t* arena_used) {
    // The daemon supplies the firmware-pinned acoustic weights and a validated
    // profile. Own all input memory so the Go buffers can be released.
    if (!acoustic || acoustic_size < 8 || !adapter || adapter_size != kAdaptationBlobBytes ||
        !profile || !arena_used) return nullptr;
    try {
        auto verifier = std::make_unique<RoomVerifier>();
        verifier->acoustic.assign(acoustic, acoustic + acoustic_size);
        std::memcpy(verifier->adapter.data(), adapter, adapter_size);
        verifier->profile = *profile;
        if (!verifier->open()) return nullptr;
        *arena_used = verifier->interpreter->arena_used_bytes();
        return verifier.release();
    } catch (...) {
        return nullptr;
    }
}

int tater_mww_room_score(void* handle, const int16_t* pcm, size_t samples, double* score) {
    if (!handle || !pcm || samples != kPcmSamples || !score) return 0;
    return static_cast<RoomVerifier*>(handle)->score(pcm, score);
}

void tater_mww_room_destroy(void* handle) {
    delete static_cast<RoomVerifier*>(handle);
}
