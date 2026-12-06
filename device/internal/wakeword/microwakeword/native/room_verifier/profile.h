#pragma once

#include "../c_api.h"

namespace tater_verifier {
constexpr int kPdfCount = 324;
constexpr int kPhoneCount = 41;
constexpr int kPhoneFrames = 50;
constexpr int kMaxFeatures = 28;
using Pronunciation = tater_mww_room_pronunciation;
using Phrase = tater_mww_room_phrase;
using DecoderGroup = tater_mww_room_group;
using Profile = tater_mww_room_profile;
}
