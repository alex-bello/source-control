// Native MSI actions. PlanPath is read-only. File and ownership registry writes
// belong to MSI; only the shared user Path requires a reversible edit.
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <msiquery.h>
#include <bcrypt.h>
#include <memory>
#include <string>
#include <vector>

using std::wstring;
constexpr wchar_t stateKey[] = L"Software\\SourceControlCLI\\Installer";

static UINT fail(MSIHANDLE session, const wstring& message) {
    PMSIHANDLE record = MsiCreateRecord(1);
    MsiRecordSetStringW(record, 0, L"[1]");
    MsiRecordSetStringW(record, 1, message.c_str());
    MsiProcessMessage(session, INSTALLMESSAGE_ERROR, record);
    return ERROR_INSTALL_FAILURE;
}

static wstring property(MSIHANDLE session, const wchar_t* name) {
    DWORD length = 0;
    wchar_t empty = 0;
    UINT result = MsiGetPropertyW(session, name, &empty, &length);
    if (result == ERROR_SUCCESS) return {};
    if (result != ERROR_MORE_DATA) throw result;
    wstring value(++length, 0);
    result = MsiGetPropertyW(session, name, value.data(), &length);
    if (result != ERROR_SUCCESS) throw result;
    value.resize(length);
    return value;
}

static void set(MSIHANDLE session, const wchar_t* name, const wstring& value) {
    UINT result = MsiSetPropertyW(session, name, value.c_str());
    if (result != ERROR_SUCCESS) throw result;
}

static wstring normalize(wstring dir, DWORD type) {
    const auto start = dir.find_first_not_of(L" \t\"");
    if (start == wstring::npos) return {};
    dir = dir.substr(start, dir.find_last_not_of(L" \t\"") - start + 1);
    if (type == REG_EXPAND_SZ) {
        DWORD size = ExpandEnvironmentStringsW(dir.c_str(), nullptr, 0);
        wstring expanded(size, 0);
        if (!size || ExpandEnvironmentStringsW(dir.c_str(), expanded.data(), size) != size)
            throw ERROR_INVALID_DATA;
        expanded.resize(size - 1);
        dir = std::move(expanded);
    }
    for (auto& ch : dir) if (ch == L'/') ch = L'\\';
    while (!dir.empty() && dir.back() == L'\\') dir.pop_back();
    return dir;
}

static wstring marker(const wchar_t* name) {
    std::vector<wchar_t> data(32768);
    DWORD bytes = static_cast<DWORD>(data.size() * sizeof(wchar_t));
    if (RegGetValueW(HKEY_CURRENT_USER, stateKey, name, RRF_RT_REG_SZ,
                     nullptr, data.data(), &bytes) != ERROR_SUCCESS) return {};
    wstring value = data.data();
    if (bytes != (value.size() + 1) * sizeof(wchar_t)) return {};
    return value;
}

// An MSI registration alone does not make a manual replacement ours.
// Hash the actual file without following a link or opening it for execution.
static bool matchesPayload(const wstring& file) {
    const auto expected = marker(L"PayloadSHA256");
    if (expected.size() != 64) return false;
    HANDLE rawFile = CreateFileW(file.c_str(), GENERIC_READ, FILE_SHARE_READ, nullptr,
                                 OPEN_EXISTING, FILE_FLAG_OPEN_REPARSE_POINT, nullptr);
    if (rawFile == INVALID_HANDLE_VALUE) return false;
    std::unique_ptr<void, decltype(&CloseHandle)> handle(rawFile, CloseHandle);
    BY_HANDLE_FILE_INFORMATION info{};
    if (!GetFileInformationByHandle(handle.get(), &info) || info.nNumberOfLinks != 1 ||
        (info.dwFileAttributes & (FILE_ATTRIBUTE_DIRECTORY | FILE_ATTRIBUTE_REPARSE_POINT))) return false;

    BCRYPT_HASH_HANDLE rawHash = nullptr;
    if (BCryptCreateHash(BCRYPT_SHA256_ALG_HANDLE, &rawHash, nullptr, 0, nullptr, 0, 0) < 0) return false;
    std::unique_ptr<void, decltype(&BCryptDestroyHash)> hash(rawHash, BCryptDestroyHash);
    BYTE buffer[16384];
    DWORD count = 0;
    do {
        if (!ReadFile(handle.get(), buffer, sizeof(buffer), &count, nullptr)) return false;
        if (count && BCryptHashData(hash.get(), buffer, count, 0) < 0) return false;
    } while (count);

    BYTE digest[32];
    if (BCryptFinishHash(hash.get(), digest, sizeof(digest), 0) < 0) return false;
    constexpr wchar_t hex[] = L"0123456789ABCDEF";
    wstring actual;
    for (auto byte : digest) {
        actual += hex[byte >> 4];
        actual += hex[byte & 15];
    }
    return actual == expected;
}

struct UserPath {
    DWORD type = REG_NONE;
    wstring value;

    // Keep absence distinct from an empty string and preserve the registry
    // type and raw references such as %USERPROFILE% through rollback.
    wstring encode() const { return wchar_t(L'0' + type) + value; }
};

static UserPath readPath() {
    UserPath path;
    std::vector<wchar_t> data(32768);
    DWORD bytes = static_cast<DWORD>(data.size() * sizeof(wchar_t));
    LSTATUS status = RegGetValueW(HKEY_CURRENT_USER, L"Environment", L"Path",
        RRF_RT_REG_SZ | RRF_RT_REG_EXPAND_SZ | RRF_NOEXPAND, &path.type, data.data(), &bytes);
    if (status == ERROR_FILE_NOT_FOUND) return {};
    if (status != ERROR_SUCCESS) throw status;
    path.value = data.data();
    if (bytes != (path.value.size() + 1) * sizeof(wchar_t)) throw ERROR_INVALID_DATA;
    return path;
}

// Never remove an equivalent entry typed by the user. Only the exact
// spelling we appended is ours, even if another spelling also resolves.
static UserPath editPath(UserPath path, const wstring& dir, bool removing, bool& owned) {
    bool found = false;
    size_t exact = wstring::npos;
    for (size_t start = 0; ; ) {
        const auto end = path.value.find(L';', start);
        auto entry = path.value.substr(start, end - start);
        if (entry == dir) exact = start;
        if (CompareStringOrdinal(normalize(entry, path.type).c_str(), -1, dir.c_str(), -1, TRUE) == CSTR_EQUAL)
            found = true;
        if (end == wstring::npos) break;
        start = end + 1;
    }
    if (removing) {
        if (owned && exact != wstring::npos) {
            if (exact > 0) path.value.erase(exact - 1, dir.size() + 1);
            else path.value.erase(0, dir.size() + 1);
        }
    } else if (!found) {
        if (!path.value.empty()) path.value += L';';
        path.value += dir;
        if (path.value.size() >= 32767) throw ERROR_BUFFER_OVERFLOW;
        if (path.type == REG_NONE) path.type = REG_EXPAND_SZ;
        owned = true;
    } else {
        owned = owned && exact != wstring::npos;
    }
    return path;
}

extern "C" __declspec(dllexport) UINT __stdcall PlanPath(MSIHANDLE session) {
    try {
        const bool removing = property(session, L"REMOVE") == L"ALL";
        wstring dir = property(session, L"InstallDir");
        if (dir.empty() || dir.back() != L'\\' || dir.find(L';') != wstring::npos)
            return fail(session, L"Cannot add this install directory to PATH: " + dir);

        const auto directory = dir.substr(0, dir.size() - 1);
        DWORD directoryAttrs = GetFileAttributesW(directory.c_str());
        if (directoryAttrs == INVALID_FILE_ATTRIBUTES) {
            DWORD error = GetLastError();
            if (error != ERROR_FILE_NOT_FOUND && error != ERROR_PATH_NOT_FOUND)
                return fail(session, L"Cannot inspect " + directory + L". Check access and retry.");
        } else if (!(directoryAttrs & FILE_ATTRIBUTE_DIRECTORY) || (directoryAttrs & FILE_ATTRIBUTE_REPARSE_POINT)) {
            return fail(session, L"Unsafe install directory: " + directory + L". Move it aside before retrying.");
        }

        DWORD ownedValue = 0, bytes = sizeof(ownedValue);
        // The ownership marker and payload digest identify an existing
        // installation across major-upgrade transactions. WiX does not always
        // expose Installed or WIX_UPGRADE_DETECTED to this immediate action
        // for per-user upgrades, so those transient properties cannot gate
        // ownership of the existing file.
        bool managed = marker(L"InstallDir") == dir &&
            RegGetValueW(HKEY_CURRENT_USER, stateKey, L"PathOwned", RRF_RT_REG_DWORD,
                         nullptr, &ownedValue, &bytes) == ERROR_SUCCESS;

        const wstring file = dir + L"sc.exe";
        DWORD attrs = GetFileAttributesW(file.c_str());
        if (attrs == INVALID_FILE_ATTRIBUTES) {
            DWORD error = GetLastError();
            if (error != ERROR_FILE_NOT_FOUND && error != ERROR_PATH_NOT_FOUND)
                return fail(session, L"Cannot inspect " + file + L". Check access and retry.");
        } else if (!managed || !matchesPayload(file)) {
            return fail(session, L"Unmanaged destination: " + file + L". Move it aside before retrying.");
        }

        dir.pop_back();
        bool owned = managed && ownedValue == 1;
        const UserPath before = readPath();
        const UserPath after = editPath(before, dir, removing, owned);
        set(session, L"PathOwned", owned ? L"1" : L"0");
        if (before.value != after.value) {
            // Prefix the expected value's length so arbitrary PATH text can
            // round-trip without separators or MSI formatting.
            auto schedule = [&](const wchar_t* name, const UserPath& from, const UserPath& to) {
                set(session, name, std::to_wstring(from.encode().size()) + L":" + from.encode() + to.encode());
            };
            schedule(L"UndoPath", after, before);
            schedule(L"ApplyPath", before, after);
        }
        return ERROR_SUCCESS;
    } catch (...) {
        return fail(session, L"Cannot prepare the user PATH. Check registry permissions and PATH length.");
    }
}

extern "C" __declspec(dllexport) UINT __stdcall WritePath(MSIHANDLE session) {
    try {
        const auto data = property(session, L"CustomActionData");
        const size_t start = data.find(L':') + 1;
        const auto length = std::stoul(data.substr(0, start - 1));
        const wstring expected = data.substr(start, length);
        const wstring desired = data.substr(start + length);
        const auto current = readPath().encode();
        if (current == desired) return ERROR_SUCCESS;
        if (current != expected || desired.empty())
            return fail(session, L"User PATH changed concurrently. Check your PATH and retry.");

        const DWORD type = desired.front() - L'0';
        LSTATUS status;
        if (type == REG_NONE) {
            status = RegDeleteKeyValueW(HKEY_CURRENT_USER, L"Environment", L"Path");
        } else {
            if (type != REG_SZ && type != REG_EXPAND_SZ) throw ERROR_INVALID_DATA;
            status = RegSetKeyValueW(HKEY_CURRENT_USER, L"Environment", L"Path", type,
                                     desired.c_str() + 1, static_cast<DWORD>(desired.size() * sizeof(wchar_t)));
        }
        if (status != ERROR_SUCCESS) throw status;
        SendMessageTimeoutW(HWND_BROADCAST, WM_SETTINGCHANGE, 0, reinterpret_cast<LPARAM>(L"Environment"),
                            SMTO_ABORTIFHUNG, 1000, nullptr);
        return ERROR_SUCCESS;
    } catch (...) {
        return fail(session, L"Cannot update the user PATH. Check HKCU\\Environment permissions.");
    }
}

#ifdef TEST_ROLLBACK
extern "C" __declspec(dllexport) UINT __stdcall FailUpgrade(MSIHANDLE session) {
    return fail(session, L"Intentional failure after staging the test payload.");
}
#endif
