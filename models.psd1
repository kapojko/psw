# Manifest of the models the psw builtin provider supports (PLAN_local_bundle.md, Phase 5).
# build_install.ps1 locates these basenames under -ModelDir (recursively) and verifies
# every file it finds against these SHA256 values before installing.
# When adding a model here, also add it to engine.SupportedModels in
# internal/engine/discover.go so the runtime can resolve it.
@{
    Models = @(
        @{
            Name   = 'Ternary-Bonsai-2-4B-PTQ1_0.gguf'
            Sha256 = '56711263ec9a9ffeaa74a3a0e58dece8127cf9268404746c721113ca76994d60'
        },
        @{
            Name   = 'Ternary-Bonsai-2-9B-PTQ1_0.gguf'
            Sha256 = '3561df7ac7d26a71ffa991ac2db740b10841c3a350aa2676ccd3ff5d428b4e8b'
        }
    )
}
