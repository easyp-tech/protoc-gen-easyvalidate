using System;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Compile-time and runtime version contract between generated C# validators and EasyP.Validate.Runtime.
    /// </summary>
    public static class GencodeVersion
    {
        /// <summary>Current gencode ABI version supported by this runtime.</summary>
        public const int Current = 1;

        /// <summary>Minimum gencode ABI version supported by this runtime.</summary>
        public const int MinSupported = 1;

        /// <summary>Maximum gencode ABI version supported by this runtime.</summary>
        public const int MaxSupported = 1;

        /// <summary>Verifies that generated code targets a supported runtime ABI version.</summary>
        public static void Enforce(int version)
        {
            if (version < MinSupported || version > MaxSupported)
            {
                throw new InvalidOperationException(
                    $"protoc-gen-easyvalidate gencode version {version} is incompatible with runtime version {Current} (supported: {MinSupported}..{MaxSupported}).");
            }
        }
    }

    /// <summary>
    /// Marker interface referenced by generated code to enforce gencode version 1 compatibility at compile time.
    /// </summary>
    public interface IGencodeVersion1
    {
    }
}
