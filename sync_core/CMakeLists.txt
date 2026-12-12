add_library(sync_core STATIC src/planner.cpp)
target_compile_features(sync_core PUBLIC cxx_std_23)
target_include_directories(sync_core PUBLIC include)

find_program(CLANG_FORMAT_EXECUTABLE NAMES clang-format-18 clang-format)
if(CLANG_FORMAT_EXECUTABLE)
    file(GLOB_RECURSE format_sources CONFIGURE_DEPENDS
        "*.cpp" "*.hpp" "*.cc" "*.h" "*.cxx" "*.hxx")
    add_custom_target(format
        COMMAND "${CLANG_FORMAT_EXECUTABLE}" -i ${format_sources}
        VERBATIM)
    add_custom_target(format-check
        COMMAND "${CLANG_FORMAT_EXECUTABLE}" --dry-run --Werror ${format_sources}
        VERBATIM)
endif()

option(USB_SYNC_BUILD_CLI "Build the JSON adapter for Go" ON)
if(USB_SYNC_BUILD_CLI)
    find_package(nlohmann_json 3.11 QUIET)
    if(NOT nlohmann_json_FOUND)
        include(FetchContent)
        FetchContent_Declare(nlohmann_json
            URL https://github.com/nlohmann/json/releases/download/v3.12.0/json.tar.xz
            URL_HASH SHA256=42f6e95cad6ec532fd372391373363b62a14af6d771056dbfc86160e6dfff7aa)
        FetchContent_MakeAvailable(nlohmann_json)
    endif()
    add_executable(sync-core cli/main.cpp)
    target_link_libraries(sync-core PRIVATE sync_core nlohmann_json::nlohmann_json)
endif()

if(BUILD_TESTING)
    add_executable(planner_tests tests/planner_tests.cpp)
    target_link_libraries(planner_tests PRIVATE sync_core)
    add_test(NAME planner COMMAND planner_tests)

    find_program(GO_EXECUTABLE go)
    if(USB_SYNC_BUILD_CLI AND GO_EXECUTABLE)
        add_test(NAME go_planner
            COMMAND "${CMAKE_COMMAND}" -E env "SYNC_CORE_EXE=$<TARGET_FILE:sync-core>"
                    "${GO_EXECUTABLE}" test -count=1 ./syncEngine
            WORKING_DIRECTORY "${PROJECT_SOURCE_DIR}")
    endif()
endif()
