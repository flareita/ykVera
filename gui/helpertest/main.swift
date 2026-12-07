// Copyright 2026 flare
// SPDX-License-Identifier: Apache-2.0

import Foundation

// Development harness for HelperRunner. Not part of the app bundle.
//
//   yk-helpertest /path/to/ykvera-helper
//
// It exercises the newline-delimited JSON process protocol with a plain "list".

let helper = CommandLine.arguments.count > 1
    ? CommandLine.arguments[1]
    : "dist/ykVera.app/Contents/MacOS/ykvera-helper"
let runner = HelperRunner(helperURL: URL(fileURLWithPath: helper))
let done = DispatchSemaphore(value: 0)

runner.run(
    GuiRequest(action: "list", slot: 1, pim: 0),
    onEvent: { event in
        print("event type=\(event.event ?? "-") text=\(event.text ?? "-")")
    },
    onLog: { line in
        print("log: \(line)")
    },
    onHIDStatus: { text in
        print("hid: \(text)")
    },
    completion: { result in
        switch result {
        case .success(let event):
            print("ok=\(event.ok ?? false) error=\(event.error ?? "-") volumes=\(event.volumes?.count ?? 0)")
        case .failure(let error):
            print("failed: \(error.localizedDescription)")
        }
        done.signal()
    }
)

done.wait()
