using System;
using System.Collections.Generic;
using System.IO;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;
using EasyP.Validate.Runtime;
using Xunit;

namespace EasyP.Validate.Runtime.Tests
{
    /// <summary>
    /// Verifies 100% parity of all 25 C# format validators and UTF-8 counters against the shared
    /// <c>runtime/spec/format_vectors.json</c> specification (665 vectors).
    /// </summary>
    public sealed class FormatVectorsTests
    {
        private sealed class FormatVectorsSpec
        {
            [JsonPropertyName("version")]
            public int Version { get; set; }

            [JsonPropertyName("validators")]
            public Dictionary<string, List<FormatVector>> Validators { get; set; } = new();

            [JsonPropertyName("utf8_counts")]
            public List<Utf8CountVector> Utf8Counts { get; set; } = new();
        }

        private sealed class FormatVector
        {
            [JsonPropertyName("input")]
            public string Input { get; set; } = string.Empty;

            [JsonPropertyName("valid")]
            public bool Valid { get; set; }

            [JsonPropertyName("note")]
            public string Note { get; set; } = string.Empty;
        }

        private sealed class Utf8CountVector
        {
            [JsonPropertyName("input")]
            public string Input { get; set; } = string.Empty;

            [JsonPropertyName("code_points")]
            public ulong CodePoints { get; set; }

            [JsonPropertyName("bytes")]
            public ulong Bytes { get; set; }

            [JsonPropertyName("note")]
            public string Note { get; set; } = string.Empty;
        }

        private static string ResolveSpecPath()
        {
            string? envPath = Environment.GetEnvironmentVariable("EASYVALIDATE_FORMAT_VECTORS_PATH");
            if (!string.IsNullOrEmpty(envPath) && File.Exists(envPath))
            {
                return envPath;
            }
            string dir = AppContext.BaseDirectory;
            for (int i = 0; i < 10; i++)
            {
                string candidate = Path.Combine(dir, "spec", "format_vectors.json");
                if (File.Exists(candidate))
                {
                    return candidate;
                }
                string candidateFromRoot = Path.Combine(dir, "runtime", "spec", "format_vectors.json");
                if (File.Exists(candidateFromRoot))
                {
                    return candidateFromRoot;
                }
                DirectoryInfo? parent = Directory.GetParent(dir);
                if (parent == null)
                {
                    break;
                }
                dir = parent.FullName;
            }
            throw new FileNotFoundException("Could not locate runtime/spec/format_vectors.json");
        }

        private static FormatVectorsSpec LoadSpec()
        {
            string path = ResolveSpecPath();
            string raw = File.ReadAllText(path, Encoding.UTF8);
            FormatVectorsSpec? spec = JsonSerializer.Deserialize<FormatVectorsSpec>(raw);
            Assert.NotNull(spec);
            Assert.Equal(1, spec!.Version);
            return spec;
        }

        private static Dictionary<string, Func<string, bool>> DispatchTable()
        {
            return new Dictionary<string, Func<string, bool>>(StringComparer.Ordinal)
            {
                ["address"] = FormatValidators.IsAddress,
                ["email"] = FormatValidators.IsEmail,
                ["host_and_port_optional"] = s => FormatValidators.IsHostAndPort(s, false),
                ["host_and_port_required"] = s => FormatValidators.IsHostAndPort(s, true),
                ["hostname"] = FormatValidators.IsHostname,
                ["http_header_name_loose"] = s => FormatValidators.IsHttpHeaderName(s, false),
                ["http_header_name_strict"] = s => FormatValidators.IsHttpHeaderName(s, true),
                ["http_header_value_loose"] = s => FormatValidators.IsHttpHeaderValue(s, false),
                ["http_header_value_strict"] = s => FormatValidators.IsHttpHeaderValue(s, true),
                ["ip"] = FormatValidators.IsIp,
                ["ip_prefix"] = FormatValidators.IsIpPrefix,
                ["ip_with_prefixlen"] = FormatValidators.IsIpWithPrefixLen,
                ["ipv4"] = FormatValidators.IsIpv4,
                ["ipv4_prefix"] = FormatValidators.IsIpv4Prefix,
                ["ipv4_with_prefixlen"] = FormatValidators.IsIpv4WithPrefixLen,
                ["ipv6"] = FormatValidators.IsIpv6,
                ["ipv6_prefix"] = FormatValidators.IsIpv6Prefix,
                ["ipv6_with_prefixlen"] = FormatValidators.IsIpv6WithPrefixLen,
                ["protobuf_dot_fqn"] = FormatValidators.IsProtobufDotFqn,
                ["protobuf_fqn"] = FormatValidators.IsProtobufFqn,
                ["tuuid"] = FormatValidators.IsTuuid,
                ["ulid"] = FormatValidators.IsUlid,
                ["uri"] = FormatValidators.IsUri,
                ["uri_ref"] = FormatValidators.IsUriRef,
                ["uuid"] = FormatValidators.IsUuid,
            };
        }

        [Fact]
        public void AllFormatVectorsMatchSpec()
        {
            FormatVectorsSpec spec = LoadSpec();
            Dictionary<string, Func<string, bool>> dispatch = DispatchTable();
            Assert.Equal(dispatch.Count, spec.Validators.Count);

            int totalVectors = 0;
            foreach (KeyValuePair<string, List<FormatVector>> entry in spec.Validators)
            {
                string name = entry.Key;
                Assert.True(dispatch.TryGetValue(name, out Func<string, bool>? fn), $"Missing validator binding for {name}");
                List<FormatVector> vectors = entry.Value;
                Assert.NotEmpty(vectors);
                for (int i = 0; i < vectors.Count; i++)
                {
                    FormatVector vec = vectors[i];
                    bool got = fn!(vec.Input);
                    Assert.True(
                        vec.Valid == got,
                        $"{name}[{i}]({vec.Input}) [{vec.Note}]: got {got}, want {vec.Valid}");
                    totalVectors++;
                }
            }

            Assert.Equal(650, totalVectors);
        }

        [Fact]
        public void IpHelperParityMatchesSpec()
        {
            FormatVectorsSpec spec = LoadSpec();
            var helpers = new Dictionary<string, Func<string, bool>>(StringComparer.Ordinal)
            {
                ["ip"] = s => FormatValidators.IsIpVersion(s, 0L),
                ["ipv4"] = s => FormatValidators.IsIpVersion(s, 4L),
                ["ipv6"] = s => FormatValidators.IsIpVersion(s, 6L),
                ["ip_prefix"] = s => FormatValidators.IsIpPrefixCheck(s, 0L, true),
                ["ipv4_prefix"] = s => FormatValidators.IsIpPrefixCheck(s, 4L, true),
                ["ipv6_prefix"] = s => FormatValidators.IsIpPrefixCheck(s, 6L, true),
                ["ip_with_prefixlen"] = s => FormatValidators.IsIpPrefixCheck(s, 0L, false),
                ["ipv4_with_prefixlen"] = s => FormatValidators.IsIpPrefixCheck(s, 4L, false),
                ["ipv6_with_prefixlen"] = s => FormatValidators.IsIpPrefixCheck(s, 6L, false),
            };

            foreach (KeyValuePair<string, Func<string, bool>> entry in helpers)
            {
                Assert.True(spec.Validators.TryGetValue(entry.Key, out List<FormatVector>? vectors));
                for (int i = 0; i < vectors!.Count; i++)
                {
                    FormatVector vec = vectors[i];
                    bool got = entry.Value(vec.Input);
                    Assert.True(
                        vec.Valid == got,
                        $"helper {entry.Key}[{i}]({vec.Input}) [{vec.Note}]: got {got}, want {vec.Valid}");
                }
            }
        }

        [Fact]
        public void Utf8CountVectorsMatchSpec()
        {
            FormatVectorsSpec spec = LoadSpec();
            Assert.Equal(15, spec.Utf8Counts.Count);

            for (int i = 0; i < spec.Utf8Counts.Count; i++)
            {
                Utf8CountVector vec = spec.Utf8Counts[i];
                byte[] utf8 = Encoding.UTF8.GetBytes(vec.Input);
                Assert.True(FormatValidators.IsValidUtf8(utf8), $"utf8_counts[{i}] invalid UTF-8: {vec.Note}");
                Assert.Equal(vec.CodePoints, FormatValidators.Utf8Len(vec.Input));
                Assert.Equal(vec.Bytes, FormatValidators.Utf8ByteLen(vec.Input));
            }
        }
    }
}
