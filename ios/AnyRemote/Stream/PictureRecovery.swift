/// A desktop stream can resume at a fresh keyframe. Replaying old frames would
/// delay new input. Restart only if two requests for a current picture failed.
struct PictureRecovery {
    enum Action: Equatable { case keyframe, restart, manual }
    private static let steps: [(Int, Action)] = [
        (1, .keyframe), (2, .keyframe), (3, .restart), (5, .restart), (8, .manual)
    ]

    @MainActor static func run(
        sleep: (Int) async throws -> Void = { try await Task.sleep(for: .seconds($0)) },
        pending: () -> Bool, perform: (Action) -> Void
    ) async {
        for (delay, action) in steps {
            guard !Task.isCancelled, pending() else { return }
            do { try await sleep(delay) } catch { return }
            guard !Task.isCancelled, pending() else { return }
            perform(action)
        }
    }
}
