# Changelog

All notable changes to this project will be documented in this file.

## [1.136.0](https://github.com/equinor/radix-operator/compare/v1.135.2..v1.136.0) - 2026-12-29

### 🚀 Features

- Enhance RadixEnvironment validation and immutability checks (#2146) - ([31f37e6](https://github.com/equinor/radix-operator/commit/31f37e6f6bdab07b5641cfc4cc953dd8c01831da)) by @ingeknudsen in [#2146](https://github.com/equinor/radix-operator/pull/2146)

- Implement validation for allowed GitHub clone URLs in RadixRegistration (#2150) - ([52c98de](https://github.com/equinor/radix-operator/commit/52c98de8e3a386cddeaf45731a33374be73442d3)) by @jacobsolbergholm in [#2150](https://github.com/equinor/radix-operator/pull/2150)


### 📚 Documentation

- Changed Omnia Radix -> Radix (#2160) - ([8c61ee1](https://github.com/equinor/radix-operator/commit/8c61ee1ff041ab9cdac192e9b43b65a28470743d)) by @emirgens in [#2160](https://github.com/equinor/radix-operator/pull/2160)


## [1.135.2](https://github.com/equinor/radix-operator/compare/v1.135.1..v1.135.2) - 2026-12-22

### 🐛 Bug Fixes

- Update nginx image to version 1.31.9-alpine3.24 in multiple configurations (#2155) - ([589a753](https://github.com/equinor/radix-operator/commit/589a753423226c69042caf44cbb6d84600d145d1)) by @ingeknudsen in [#2155](https://github.com/equinor/radix-operator/pull/2155)


## [1.135.1](https://github.com/equinor/radix-operator/compare/v1.135.0..v1.135.1) - 2026-12-18

### 🐛 Bug Fixes

- Restrict RadixBatch secretRef access (#2129) - ([ace3a45](https://github.com/equinor/radix-operator/commit/ace3a4512618745e80e1cf43cf545a2d7b11826d)) by @nilsgstrabo in [#2129](https://github.com/equinor/radix-operator/pull/2129)

- Requeue queued jobs after deleting a RadixJob (#2147) - ([a2668a0](https://github.com/equinor/radix-operator/commit/a2668a0c83f7cb06b38caf296a7ab5a144936022)) by @ingeknudsen in [#2147](https://github.com/equinor/radix-operator/pull/2147)


## [1.135.0](https://github.com/equinor/radix-operator/compare/v1.134.4..v1.135.0) - 2026-12-11

### 🚀 Features

- Refactor job scheduler and job scheduler aux deployments (#2030) - ([bb42f70](https://github.com/equinor/radix-operator/commit/bb42f70132c0b2bdc37dc7d8d273b65c6e4adc12)) by @Richard87 in [#2030](https://github.com/equinor/radix-operator/pull/2030)


### 🐛 Bug Fixes

- *(component)* Return [] instead of null (#2110) - ([083caeb](https://github.com/equinor/radix-operator/commit/083caebc6c8df19cbcfd74c6f837afa7c6eba0e7)) by @ingeknudsen in [#2110](https://github.com/equinor/radix-operator/pull/2110)

- Enable secure connection in radix-api (#2127) - ([19463b8](https://github.com/equinor/radix-operator/commit/19463b8448d0771a389b07b97425141a156178b4)) by @nilsgstrabo in [#2127](https://github.com/equinor/radix-operator/pull/2127)

- Block unsafe sub-pipeline spec (#2125) - ([734126b](https://github.com/equinor/radix-operator/commit/734126bd0ea8a645202d91a1f51b244948c13270)) by @nilsgstrabo in [#2125](https://github.com/equinor/radix-operator/pull/2125)


## [1.134.4](https://github.com/equinor/radix-operator/compare/v1.134.3..v1.134.4) - 2026-12-07

### 🐛 Bug Fixes

- *(pipeline)* Include sub-pipeline failure reason details (#2099) - ([8e915b5](https://github.com/equinor/radix-operator/commit/8e915b5082543866a85b55c9cfd0f7508bf25229)) by @nilsgstrabo in [#2099](https://github.com/equinor/radix-operator/pull/2099)

- Wait for sub-pipeline service account before creating PipelineRun (#2097) - ([b4bb8e5](https://github.com/equinor/radix-operator/commit/b4bb8e53794b5775a5fb99166c8bc177e02d086c)) by @ingeknudsen in [#2097](https://github.com/equinor/radix-operator/pull/2097)


## [1.134.3](https://github.com/equinor/radix-operator/compare/v1.134.2..v1.134.3) - 2026-12-01

### 🐛 Bug Fixes

- *(pipeline)* Update radixconfig change detection logic to perform a dry-run apply to get default values or values set by mutating webhooks (#2089) - ([2727f13](https://github.com/equinor/radix-operator/commit/2727f13b3ae222e145464fbbd43f4c5958bfe453)) by @nilsgstrabo in [#2089](https://github.com/equinor/radix-operator/pull/2089)

- *(pipeline)* Improve handling of sub-pipeline completion status (#2105) - ([464c1aa](https://github.com/equinor/radix-operator/commit/464c1aa88ee8df50680d8180a093939e925f76d8)) by @nilsgstrabo in [#2105](https://github.com/equinor/radix-operator/pull/2105)

- Update auxiliary resource deployment status descriptions and enums (#2091) - ([7973f36](https://github.com/equinor/radix-operator/commit/7973f36a094b12f465c2aef81e501db653f3fef6)) by @ingeknudsen in [#2091](https://github.com/equinor/radix-operator/pull/2091)

- Refactor reconciliation of storage for RadixBatch and RadixDeployments (#2038) - ([e5d6cd0](https://github.com/equinor/radix-operator/commit/e5d6cd0d43321bed8183fd09ff0fcd935ce2641d)) by @Richard87 in [#2038](https://github.com/equinor/radix-operator/pull/2038)


## [1.134.2](https://github.com/equinor/radix-operator/compare/v1.134.1..v1.134.2) - 2026-11-26

### 🐛 Bug Fixes

- *(pipeline)* Detect changes to dockerfile outside src, and support absolute path in dockerfileName (#2083) - ([31b01a9](https://github.com/equinor/radix-operator/commit/31b01a91b8da9f1d03dfe5728c4ac4232546aeb7)) by @nilsgstrabo in [#2083](https://github.com/equinor/radix-operator/pull/2083)

- Retain pod statuses when a running pod is deleted from a batch job (#2065) - ([bad9c73](https://github.com/equinor/radix-operator/commit/bad9c7396bb517f26be30541eab96248c35170fd)) by @ingeknudsen in [#2065](https://github.com/equinor/radix-operator/pull/2065)


## [1.134.1](https://github.com/equinor/radix-operator/compare/v1.134.0..v1.134.1) - 2026-11-25

### 🐛 Bug Fixes

- Default credentials handling in OAuth2 (#2078) - ([796aad9](https://github.com/equinor/radix-operator/commit/796aad96a5273f3eb3c8536e04e279da21444e8b)) by @Richard87 in [#2078](https://github.com/equinor/radix-operator/pull/2078)

- Get last updated time for azure key vault secrets (#2075) - ([3c38d08](https://github.com/equinor/radix-operator/commit/3c38d084c85481ff297cab232478d24d84f35bc3)) by @nilsgstrabo in [#2075](https://github.com/equinor/radix-operator/pull/2075)


## [1.134.0](https://github.com/equinor/radix-operator/compare/v1.133.3..v1.134.0) - 2026-11-19

### 🚀 Features

- *(easy-auth)* Support sidecars and extra volume mounts in helm chart - ([d7d2631](https://github.com/equinor/radix-operator/commit/d7d26315ca3cbae87918e79a459443849e5216b3)) by @Richard87 in [#2070](https://github.com/equinor/radix-operator/pull/2070)

- Radix EasyAuth (#2045) - ([5b08aeb](https://github.com/equinor/radix-operator/commit/5b08aeb3a11d2c351bbdb68d471147156a87d09e)) by @Richard87 in [#2045](https://github.com/equinor/radix-operator/pull/2045)


### 🐛 Bug Fixes

- *(easyauth)* Add dex servicemonitor (#2073) - ([eae35f3](https://github.com/equinor/radix-operator/commit/eae35f3bc8817f09c3a84655076c63ffd9c173b1)) by @Richard87 in [#2073](https://github.com/equinor/radix-operator/pull/2073)

- Enforce application administrator access for environment creation (#2047) - ([5706865](https://github.com/equinor/radix-operator/commit/57068655f1d39aa1c789f5dd88d7ea4a9a6007ce)) by @ingeknudsen in [#2047](https://github.com/equinor/radix-operator/pull/2047)


## [1.133.3](https://github.com/equinor/radix-operator/compare/v1.133.2..v1.133.3) - 2026-11-11

### 🐛 Bug Fixes

- Update go-jose and mockoidc dependencies to latest versions (#2055) - ([84156be](https://github.com/equinor/radix-operator/commit/84156beece576d5b0e0a471219fe90f6e8d4f854)) by @ingeknudsen in [#2055](https://github.com/equinor/radix-operator/pull/2055)


## [1.133.2](https://github.com/equinor/radix-operator/compare/v1.133.1..v1.133.2) - 2026-11-06

### 🐛 Bug Fixes

- Refactor pipeline build jobs to use static container name (#2025) - ([4596d21](https://github.com/equinor/radix-operator/commit/4596d2176aa66866d65ac63b66bc45ac596d474f)) by @nilsgstrabo in [#2025](https://github.com/equinor/radix-operator/pull/2025)


## [1.133.1](https://github.com/equinor/radix-operator/compare/v1.133.0..v1.133.1) - 2026-11-02

### 🐛 Bug Fixes

- Add environment name validation for CreateEnvironment and update tests (#2041) - ([1dcec8b](https://github.com/equinor/radix-operator/commit/1dcec8ba13ef46adb284b1ea2a3404ffc9764089)) by @ingeknudsen in [#2041](https://github.com/equinor/radix-operator/pull/2041)


## [1.133.0](https://github.com/equinor/radix-operator/compare/v1.132.1..v1.133.0) - 2026-10-23

### 🚀 Features

- Add support for multiple certificate issuers in dnsExternalAlias - ([b2d6e02](https://github.com/equinor/radix-operator/commit/b2d6e02b43a45470392bb12e45fa483430af3741)) by @jacobsolbergholm in [#1998](https://github.com/equinor/radix-operator/pull/1998)


### 🐛 Bug Fixes

- Update dependencies and go fix (#2019) - ([77fa85b](https://github.com/equinor/radix-operator/commit/77fa85b7510687c118f55646d1b498ede8b55891)) by @Richard87 in [#2019](https://github.com/equinor/radix-operator/pull/2019)

- Change error response (#2028) - ([e5f0882](https://github.com/equinor/radix-operator/commit/e5f0882974defb589b81ce0367dda842d7d318d5)) by @herda1 in [#2028](https://github.com/equinor/radix-operator/pull/2028)

- Update go version (#2034) - ([986eb2f](https://github.com/equinor/radix-operator/commit/986eb2f860d2c3a095d79113f5cf1a88807cc449)) by @herda1 in [#2034](https://github.com/equinor/radix-operator/pull/2034)


## [1.132.1](https://github.com/equinor/radix-operator/compare/v1.132.0..v1.132.1) - 2026-10-15

### 🐛 Bug Fixes

- Bump size of deploy keys (#2014) - ([877669e](https://github.com/equinor/radix-operator/commit/877669e2d88b3c132bc95207f3e19ffcd1fc6a50)) by @Richard87 in [#2014](https://github.com/equinor/radix-operator/pull/2014)


## [1.132.0](https://github.com/equinor/radix-operator/compare/v1.131.1..v1.132.0) - 2026-10-15

### 🚀 Features

- Migrate Oauth2 Proxy and Session Store pod config to helm chart  (#1991) - ([d387959](https://github.com/equinor/radix-operator/commit/d38795961286d47fc9210fdee418c607c623fbcb)) by @Richard87 in [#1991](https://github.com/equinor/radix-operator/pull/1991)


## [1.131.1](https://github.com/equinor/radix-operator/compare/v1.131.0..v1.131.1) - 2026-10-07

### 🐛 Bug Fixes

- Add validation on radix batch jobs (#1980) - ([5cc9fd8](https://github.com/equinor/radix-operator/commit/5cc9fd8edb4bcc2a9590a80f5537735116a8332d)) by @herda1 in [#1980](https://github.com/equinor/radix-operator/pull/1980)


### ◀️ Revert

- Remove obsolete code tied to migration of clusters. (#1983) - ([6dd1653](https://github.com/equinor/radix-operator/commit/6dd16537ceb43fceeba0ad54889ceb6bbf01de9e)) by @jacobsolbergholm in [#1983](https://github.com/equinor/radix-operator/pull/1983)


## [1.131.0](https://github.com/equinor/radix-operator/compare/v1.130.0..v1.131.0) - 2026-09-30

### 🚀 Features

- Refactor pipeline-runner to use config from configmap instead of flags (#1976) - ([6a3b975](https://github.com/equinor/radix-operator/commit/6a3b975174c18954cb338c767f1b9e83bc34c02c)) by @nilsgstrabo in [#1976](https://github.com/equinor/radix-operator/pull/1976)


## [1.130.0](https://github.com/equinor/radix-operator/compare/v1.129.0..v1.130.0) - 2026-09-29

### 🚀 Features

- Extend get applications endpoint with more registration details (#1975) - ([210b8d7](https://github.com/equinor/radix-operator/commit/210b8d735462448b0f8ca13a752dc5901b0de639)) by @Richard87 in [#1975](https://github.com/equinor/radix-operator/pull/1975)


### 🐛 Bug Fixes

- *(deps)* Bump google.golang.org/grpc (#1964) - ([313602d](https://github.com/equinor/radix-operator/commit/313602da5388f49d57e0abe8ccb4a079f66e0026)) by @dependabot[bot] in [#1964](https://github.com/equinor/radix-operator/pull/1964)

- *(deps)* Bump google.golang.org/grpc (#1968) - ([7d41ed8](https://github.com/equinor/radix-operator/commit/7d41ed8fb9b60b6069668ee9196b78b411ac91da)) by @dependabot[bot] in [#1968](https://github.com/equinor/radix-operator/pull/1968)

- Complete refactor of os.Getenv in config (#1946) - ([1297309](https://github.com/equinor/radix-operator/commit/12973094195d779c63f7b565eb1d447c5c9f870e)) by @Richard87 in [#1946](https://github.com/equinor/radix-operator/pull/1946)

- Add identity validation in key vaults  (#1971) - ([0d49789](https://github.com/equinor/radix-operator/commit/0d4978907a870c1213f53d4f44c1256696d379d6)) by @herda1 in [#1971](https://github.com/equinor/radix-operator/pull/1971)

- Migrate config1 to config2 (#1966) - ([a229fa0](https://github.com/equinor/radix-operator/commit/a229fa00c354a66eee8899860931903880194159)) by @nilsgstrabo in [#1966](https://github.com/equinor/radix-operator/pull/1966)

- Enhance pipeline validation and add tests for inline task specs (#1970) - ([148c07b](https://github.com/equinor/radix-operator/commit/148c07b9d53921dc28a63c38c21cb73428e88bfc)) by @jacobsolbergholm in [#1970](https://github.com/equinor/radix-operator/pull/1970)


## [1.129.0](https://github.com/equinor/radix-operator/compare/v1.128.0..v1.129.0) - 2026-09-07

### 🚀 Features

- Migrate options and update version with configuration fixes (#1930) - ([a39ddcd](https://github.com/equinor/radix-operator/commit/a39ddcd2dcaf4b44f436faf4fa0e2184dd6ddb6f)) by @Richard87 in [#1930](https://github.com/equinor/radix-operator/pull/1930)


## [1.128.0](https://github.com/equinor/radix-operator/compare/v1.127.0..v1.128.0) - 2026-09-01

### 🚀 Features

- *(api-server)* Rerun job returns pipeline jobId  (#1936) - ([e1149a7](https://github.com/equinor/radix-operator/commit/e1149a709b4925b4878a3934bae8dc2976492422)) by @herda1 in [#1936](https://github.com/equinor/radix-operator/pull/1936)


### 🐛 Bug Fixes

- *(api-server)* Get gitRef and gitRefType from Annotations instead (#1934) - ([84680b2](https://github.com/equinor/radix-operator/commit/84680b21a9e35066ffa3d01ba4006323020a4365)) by @herda1 in [#1934](https://github.com/equinor/radix-operator/pull/1934)

- *(api-server)* Remove deprecated secret type 'azure-blob-fuse-volume' (#1938) - ([ddeabd5](https://github.com/equinor/radix-operator/commit/ddeabd5ecc39fd71b7c4ac2663666827dc6bd156)) by @nilsgstrabo in [#1938](https://github.com/equinor/radix-operator/pull/1938)

- Potential fixes for 2 code quality findings (#1931) - ([c512c73](https://github.com/equinor/radix-operator/commit/c512c73e56aa9e28fcf87e69d45a9539bbe70b65)) by @jacobsolbergholm in [#1931](https://github.com/equinor/radix-operator/pull/1931)


## [1.127.0](https://github.com/equinor/radix-operator/compare/v1.126.1..v1.127.0) - 2026-08-25

### 🚀 Features

- Update codebase to use modern go constructs (#1905) - ([78ebc54](https://github.com/equinor/radix-operator/commit/78ebc5475549d94459e9af2c80de69fb317d4810)) by @nilsgstrabo in [#1905](https://github.com/equinor/radix-operator/pull/1905)


## [1.126.1](https://github.com/equinor/radix-operator/compare/v1.126.0..v1.126.1) - 2026-08-21

### 🐛 Bug Fixes

- Allow no schedulerPort if atleast one cron schedule is defined (#1833) - ([56625fc](https://github.com/equinor/radix-operator/commit/56625fc4e33ca30d6eb532b0b84b51bed5ccf299)) by @Richard87 in [#1833](https://github.com/equinor/radix-operator/pull/1833)


## [1.126.0](https://github.com/equinor/radix-operator/compare/v1.125.0..v1.126.0) - 2026-08-19

### 🚀 Features

- Return cron schedules for the job component. (#1888) - ([f2047b6](https://github.com/equinor/radix-operator/commit/f2047b6f770171ccaf4197ba3452eab7cd00506d)) by @jacobsolbergholm in [#1888](https://github.com/equinor/radix-operator/pull/1888)


### 🐛 Bug Fixes

- Validate subdomain length constrain (#1900) - ([a4f673a](https://github.com/equinor/radix-operator/commit/a4f673abebc4acd8fe71ed8de5fc1dc291436483)) by @herda1 in [#1900](https://github.com/equinor/radix-operator/pull/1900)

- Remove deprecated field ´deployment´ (#1903) - ([16206ff](https://github.com/equinor/radix-operator/commit/16206ff1d328f06c299b347c419beb6ba29635f3)) by @herda1 in [#1903](https://github.com/equinor/radix-operator/pull/1903)


## [1.125.0](https://github.com/equinor/radix-operator/compare/v1.124.1..v1.125.0) - 2026-08-12

### 🚀 Features

- Include nextCronRun in component builder and deployment models (#1883) - ([1c3e4e0](https://github.com/equinor/radix-operator/commit/1c3e4e0aba8ce3526ab73926d971b2d949c4d0bf)) by @jacobsolbergholm in [#1883](https://github.com/equinor/radix-operator/pull/1883)


### 🐛 Bug Fixes

- *(deps)* Bump github.com/go-git/go-git/v5 (#1891) - ([568dd3f](https://github.com/equinor/radix-operator/commit/568dd3f79d48035fb891df1d63db5c39b62f99d7)) by @dependabot[bot] in [#1891](https://github.com/equinor/radix-operator/pull/1891)

- Remove legacy sharedSecret from radixRegistration (#1886) - ([6dc3b7b](https://github.com/equinor/radix-operator/commit/6dc3b7b1d7277bcd5141859b85a65b3dca11fdb2)) by @Richard87 in [#1886](https://github.com/equinor/radix-operator/pull/1886)

- Set TTLSecondsAfterFinished on pipeline and build jobs (#1895) - ([37a1374](https://github.com/equinor/radix-operator/commit/37a1374b1c9cd98d3cb47ffda8a5c7f3c8ad1d93)) by @nilsgstrabo in [#1895](https://github.com/equinor/radix-operator/pull/1895)

- Ensure job aux deployment is recreated if selector labels are modified (#1887) - ([bf08b8b](https://github.com/equinor/radix-operator/commit/bf08b8ba4b94a070b2b1333261b0b8062c586912)) by @nilsgstrabo in [#1887](https://github.com/equinor/radix-operator/pull/1887)


## [1.124.1](https://github.com/equinor/radix-operator/compare/v1.124.0..v1.124.1) - 2026-08-06

### 🐛 Bug Fixes

- Move sharedSecret to Kubernetes secret and restrict access to admins (#1818) - ([db21aa4](https://github.com/equinor/radix-operator/commit/db21aa41f824c05491523e1a2a9a95846ab38fc5)) by @Richard87 in [#1818](https://github.com/equinor/radix-operator/pull/1818)


### ⚙️ Miscellaneous Tasks

- Do not fail fast when creating images (#1881) - ([9955a1f](https://github.com/equinor/radix-operator/commit/9955a1f03cc6c472e646b351609a183c2d98090a)) by @Richard87 in [#1881](https://github.com/equinor/radix-operator/pull/1881)


## [1.124.0](https://github.com/equinor/radix-operator/compare/v1.123.0..v1.124.0) - 2026-07-30

### 🚀 Features

- *(logs)* Add ´previous´ parameter in GetEnvironmentAuxiliaryResourcePodLog endpoint  (#1873) - ([1882051](https://github.com/equinor/radix-operator/commit/18820510cefce41069332c42755f57658b35af3f)) by @herda1 in [#1873](https://github.com/equinor/radix-operator/pull/1873)


## [1.123.0](https://github.com/equinor/radix-operator/compare/v1.122.2..v1.123.0) - 2026-07-28

### 🚀 Features

- Store cron schedule as annotation on RadixBatch, and return it through the API. (#1865) - ([bb9d134](https://github.com/equinor/radix-operator/commit/bb9d13497d33aef00abd186bc3c2f20f013088b7)) by @jacobsolbergholm in [#1865](https://github.com/equinor/radix-operator/pull/1865)


### 🐛 Bug Fixes

- *(deps)* Bump go version and dependencies (#1869) - ([f6475d9](https://github.com/equinor/radix-operator/commit/f6475d90894bc03cfb820daf23e8ee94a44c9559)) by @nilsgstrabo in [#1869](https://github.com/equinor/radix-operator/pull/1869)


## [1.122.2](https://github.com/equinor/radix-operator/compare/v1.122.1..v1.122.2) - 2026-07-24

### 🐛 Bug Fixes

- Custom radix arguments to sub pipeline not populated for promote and deploy jobs (#1855) - ([a48af74](https://github.com/equinor/radix-operator/commit/a48af746453c884a15d0b975e6b258ce4aa95927)) by @nilsgstrabo in [#1855](https://github.com/equinor/radix-operator/pull/1855)


## [1.122.1](https://github.com/equinor/radix-operator/compare/v1.122.0..v1.122.1) - 2026-07-23

### 🐛 Bug Fixes

- Resolve environments mapped to tags for github webhook push events (#1857) - ([611013a](https://github.com/equinor/radix-operator/commit/611013a4ca9d3f28f82f0786741da56a90eed0ed)) by @nilsgstrabo in [#1857](https://github.com/equinor/radix-operator/pull/1857)


## [1.122.0](https://github.com/equinor/radix-operator/compare/v1.121.1..v1.122.0) - 2026-07-22

### 🚀 Features

- Support in API to set and fetch annotations regarding federated credential migraton (#1845) - ([9dc79e7](https://github.com/equinor/radix-operator/commit/9dc79e7fbc07a43be097f8883cebffea49acf8e0)) by @jacobsolbergholm in [#1845](https://github.com/equinor/radix-operator/pull/1845)

- Get annotation in get application (#1846) - ([169e33e](https://github.com/equinor/radix-operator/commit/169e33eaf444c7980bae2610b21223e44696eb1e)) by @herda1 in [#1846](https://github.com/equinor/radix-operator/pull/1846)


### 🐛 Bug Fixes

- *(api)* Make HasFederatedCredentialAnnotation bool (#1849) - ([976bfe9](https://github.com/equinor/radix-operator/commit/976bfe98c6a0ef4472b14ab7a76249e91bf54092)) by @herda1 in [#1849](https://github.com/equinor/radix-operator/pull/1849)


## [1.121.1](https://github.com/equinor/radix-operator/compare/v1.121.0..v1.121.1) - 2026-07-10

### 🐛 Bug Fixes

- More logging for GitHub Push events (#1837) - ([56cee44](https://github.com/equinor/radix-operator/commit/56cee441f02ff7821be18dbd6f65c50c2a9c2118)) by @Richard87 in [#1837](https://github.com/equinor/radix-operator/pull/1837)

- Allow api-server to create events (#1840) - ([121b8c3](https://github.com/equinor/radix-operator/commit/121b8c3516ace1498a95a39333476be074dbb171)) by @Richard87 in [#1840](https://github.com/equinor/radix-operator/pull/1840)


## [1.121.0](https://github.com/equinor/radix-operator/compare/v1.120.4..v1.121.0) - 2026-07-08

### 🚀 Features

- Replace gateway api XListenerSet with ListenerSet (#1799) - ([55b9f8c](https://github.com/equinor/radix-operator/commit/55b9f8c155e61b30f5a7b88d4eed4edd7ba8a799)) by @nilsgstrabo in [#1799](https://github.com/equinor/radix-operator/pull/1799)


## [1.120.4](https://github.com/equinor/radix-operator/compare/v1.120.3..v1.120.4) - 2026-07-08

### 🐛 Bug Fixes

- Add Retry on conflict for patching job objects (#1829) - ([34b0dd9](https://github.com/equinor/radix-operator/commit/34b0dd9a497d1a8481ad9fadd67a9000d984969c)) by @Richard87 in [#1829](https://github.com/equinor/radix-operator/pull/1829)


## [1.120.3](https://github.com/equinor/radix-operator/compare/v1.120.2..v1.120.3) - 2026-07-08

### 🐛 Bug Fixes

- Stopping of waiting jobs (#1823) - ([78d1670](https://github.com/equinor/radix-operator/commit/78d1670226dc303b5862944ebe1128218cc247a8)) by @Richard87 in [#1823](https://github.com/equinor/radix-operator/pull/1823)


## [1.120.2](https://github.com/equinor/radix-operator/compare/v1.120.1..v1.120.2) - 2026-07-06

### 🐛 Bug Fixes

- Remove ACR secrets (#1815) - ([be67e44](https://github.com/equinor/radix-operator/commit/be67e44c4448654b1f59096573b1ddb69d89597a)) by @Richard87 in [#1815](https://github.com/equinor/radix-operator/pull/1815)


## [1.120.1](https://github.com/equinor/radix-operator/compare/v1.120.0..v1.120.1) - 2026-07-02

### 🐛 Bug Fixes

- Overriding envvar from batch should reset any value from configmap/secret (#1804) - ([37756de](https://github.com/equinor/radix-operator/commit/37756dea03fce4c6e769dadd53ffaa6d58e7f721)) by @Richard87 in [#1804](https://github.com/equinor/radix-operator/pull/1804)

- Bugfix queuing jobs (#1800) - ([da2e4e0](https://github.com/equinor/radix-operator/commit/da2e4e09c256dc80a7593c25887cc64f143aefbb)) by @Richard87 in [#1800](https://github.com/equinor/radix-operator/pull/1800)

- Remove ACR tasks (#1810) - ([39467e5](https://github.com/equinor/radix-operator/commit/39467e5cf8735f7cae4f2732a25f247fe6ef3110)) by @Richard87 in [#1810](https://github.com/equinor/radix-operator/pull/1810)


## [1.120.0](https://github.com/equinor/radix-operator/compare/v1.119.1..v1.120.0) - 2026-06-23

### 🚀 Features

- Implement Cron jobs (#1662) - ([beb5c1f](https://github.com/equinor/radix-operator/commit/beb5c1f3e50825142ebcd4a3431e1b4de5f8a708)) by @jacobsolbergholm in [#1662](https://github.com/equinor/radix-operator/pull/1662)

- Remove redundant validation check. (#1794) - ([317c1a5](https://github.com/equinor/radix-operator/commit/317c1a52565f4f58205ff78d03986fb5cb241b8c)) by @jacobsolbergholm in [#1794](https://github.com/equinor/radix-operator/pull/1794)


## [1.119.1](https://github.com/equinor/radix-operator/compare/v1.119.0..v1.119.1) - 2026-06-18

### 🐛 Bug Fixes

- *(pipeline-runner)* Update status while running (#1787) - ([493c8e2](https://github.com/equinor/radix-operator/commit/493c8e252a050a149f1782e278805e785fb310d5)) by @herda1 in [#1787](https://github.com/equinor/radix-operator/pull/1787)

- *(radix-job)* Add resolved commit id and store it (#1781) - ([208c1a8](https://github.com/equinor/radix-operator/commit/208c1a8905433c87a72de977df8d5c886cc2b500)) by @herda1 in [#1781](https://github.com/equinor/radix-operator/pull/1781)


## [1.119.0](https://github.com/equinor/radix-operator/compare/v1.118.0..v1.119.0) - 2026-06-16

### 🚀 Features

- *(api-server)* Add namespace to identity and include identity in hpa triggers (#1773) - ([59488e8](https://github.com/equinor/radix-operator/commit/59488e821a947b5f9d0fe58e9973d4de425c5282)) by @nilsgstrabo in [#1773](https://github.com/equinor/radix-operator/pull/1773)


### 🐛 Bug Fixes

- Remove custom service account and roles for GitHub webhook (#1780) - ([53ce3bf](https://github.com/equinor/radix-operator/commit/53ce3bfca78160930ebe6214c74c82a4dd36dfdb)) by @Richard87 in [#1780](https://github.com/equinor/radix-operator/pull/1780)


## [1.118.0](https://github.com/equinor/radix-operator/compare/v1.117.3..v1.118.0) - 2026-06-12

### 🚀 Features

- Migrate GitHub webhook to api-server (#1767) - ([9fa268e](https://github.com/equinor/radix-operator/commit/9fa268e87e5458c9172db3ff96a70a528218b2cd)) by @Richard87 in [#1767](https://github.com/equinor/radix-operator/pull/1767)


## [1.117.3](https://github.com/equinor/radix-operator/compare/v1.117.2..v1.117.3) - 2026-06-10

### 🐛 Bug Fixes

- Minor CodeQL suggestions (#1761) - ([cf1c4ed](https://github.com/equinor/radix-operator/commit/cf1c4ed40349ba855e92a2208ccb66403a8342d8)) by @Richard87 in [#1761](https://github.com/equinor/radix-operator/pull/1761)

- Shell injection vulnerabilities in git clone commands (#1764) - ([5cdbdd9](https://github.com/equinor/radix-operator/commit/5cdbdd9c9e0be11bf71fd2360f986a61d2d76d2b)) by @Richard87 in [#1764](https://github.com/equinor/radix-operator/pull/1764)


## [1.117.2](https://github.com/equinor/radix-operator/compare/v1.117.1..v1.117.2) - 2026-06-05

### 🐛 Bug Fixes

- *(deps)* Bump the go_modules group across 1 directory with 3 updates (#1756) - ([c480c26](https://github.com/equinor/radix-operator/commit/c480c26ab56cb90b71631c287fb6e0577d429d2d)) by @dependabot[bot] in [#1756](https://github.com/equinor/radix-operator/pull/1756)


## [1.117.1](https://github.com/equinor/radix-operator/compare/v1.117.0..v1.117.1) - 2026-06-04

### 🐛 Bug Fixes

- *(deps)* Bump github.com/go-git/go-git/v5 (#1711) - ([655afa7](https://github.com/equinor/radix-operator/commit/655afa7ebb91c26251f6c4de86c9c1e93ac1c783)) by @dependabot[bot] in [#1711](https://github.com/equinor/radix-operator/pull/1711)


### ⚙️ Miscellaneous Tasks

- Update README And Catalog-Info for Radix API Server (#1754) - ([4e8ff12](https://github.com/equinor/radix-operator/commit/4e8ff1294c162c93fbb233332e20beb9d87fb288)) by @Richard87 in [#1754](https://github.com/equinor/radix-operator/pull/1754)


## [1.117.0](https://github.com/equinor/radix-operator/compare/v1.116.0..v1.117.0) - 2026-06-04

### 🚀 Features

- Remove radix-api related code, rename radix-api to radix api-server (#1742) - ([ca54a88](https://github.com/equinor/radix-operator/commit/ca54a88ba4037d3d21002db6c57ac7b286dfc81b)) by @Richard87 in [#1742](https://github.com/equinor/radix-operator/pull/1742)

- Remove legacy ingress code (#1745) - ([2724954](https://github.com/equinor/radix-operator/commit/272495491be98848da0b94e7f9d6ff90497425ea)) by @herda1 in [#1745](https://github.com/equinor/radix-operator/pull/1745)


### 🐛 Bug Fixes

- *(tests)* Add missing env variable and add tests to verify configs are set  (#1749) - ([555203e](https://github.com/equinor/radix-operator/commit/555203ee78147eaeef5fac33d5ec4c8992b1f04d)) by @herda1 in [#1749](https://github.com/equinor/radix-operator/pull/1749)

- Add ServiceMonitor for API server (#1732) - ([8665b11](https://github.com/equinor/radix-operator/commit/8665b119ad8a5597f83c436016da436d5d8acc8f)) by @Richard87 in [#1732](https://github.com/equinor/radix-operator/pull/1732)


### ⚙️ Miscellaneous Tasks

- Add skill-creator from radix-internal (#1746) - ([72214eb](https://github.com/equinor/radix-operator/commit/72214eba5cba486f5574d64f83b30e3037da7eb4)) by @emirgens in [#1746](https://github.com/equinor/radix-operator/pull/1746)


## New Contributors ❤️

* @herda1 made their first contribution in [#1745](https://github.com/equinor/radix-operator/pull/1745)
## [1.116.0](https://github.com/equinor/radix-operator/compare/v1.115.0..v1.116.0) - 2026-05-20

### 🚀 Features

- Bundle API server with Radix operator (#1707) - ([837f44c](https://github.com/equinor/radix-operator/commit/837f44c22b491acaf46f9241bd5ed925ff6be67f)) by @Richard87 in [#1707](https://github.com/equinor/radix-operator/pull/1707)


### 🐛 Bug Fixes

- Build api-server docker images (#1725) - ([962e381](https://github.com/equinor/radix-operator/commit/962e381e96101f8ad6f012a6fc2662e8ac1ab00c)) by @Richard87 in [#1725](https://github.com/equinor/radix-operator/pull/1725)


## [1.115.0](https://github.com/equinor/radix-operator/compare/v1.114.3..v1.115.0) - 2026-05-18

### 🚀 Features

- Add dynamic image parameter support for sub-pipelines (#1699) - ([c7ee370](https://github.com/equinor/radix-operator/commit/c7ee370d48153d5d359c856de20e3cc228250d7a)) by @Richard87 in [#1699](https://github.com/equinor/radix-operator/pull/1699)


## [1.114.3](https://github.com/equinor/radix-operator/compare/v1.114.2..v1.114.3) - 2026-05-15

### 🐛 Bug Fixes

- Explicitly set AutomountServiceAccountToken on all pods managed by Radix (#1710) - ([3139138](https://github.com/equinor/radix-operator/commit/3139138090cca20d3937189c962c1392728bef6f)) by @nilsgstrabo in [#1710](https://github.com/equinor/radix-operator/pull/1710)

- Always keep CRDs (#1709) - ([20d04b6](https://github.com/equinor/radix-operator/commit/20d04b671462ed773e71133a7ffd7b4f06156564)) by @Richard87 in [#1709](https://github.com/equinor/radix-operator/pull/1709)


## [1.114.2](https://github.com/equinor/radix-operator/compare/v1.114.1..v1.114.2) - 2026-05-07

### 🐛 Bug Fixes

- Remove all code related to decomissioned external-dns (#1703) - ([7d4b897](https://github.com/equinor/radix-operator/commit/7d4b897b855c587615adeea1cc554536687299a6)) by @nilsgstrabo in [#1703](https://github.com/equinor/radix-operator/pull/1703)


## [1.114.1](https://github.com/equinor/radix-operator/compare/v1.114.0..v1.114.1) - 2026-05-07

### 🐛 Bug Fixes

- Remove deprecated PreviewGatewayModeAnnotation and clean up related logic (#1695) - ([8fe4ce3](https://github.com/equinor/radix-operator/commit/8fe4ce361dd105f4cee0b9bf4d5538b9c2122ff9)) by @Richard87 in [#1695](https://github.com/equinor/radix-operator/pull/1695)


## [1.114.0](https://github.com/equinor/radix-operator/compare/v1.113.1..v1.114.0) - 2026-04-29

### 🚀 Features

- Always run oauth2-proxy in proxy mode (#1687) - ([5e4f7ae](https://github.com/equinor/radix-operator/commit/5e4f7ae5792b5c7569605afcff6e95b246c5e974)) by @nilsgstrabo in [#1687](https://github.com/equinor/radix-operator/pull/1687)


## [1.113.1](https://github.com/equinor/radix-operator/compare/v1.113.0..v1.113.1) - 2026-04-27

### 🐛 Bug Fixes

- *(deps)* Bump dependencies (#1680) - ([1206d90](https://github.com/equinor/radix-operator/commit/1206d9002629ac76e332e7bdd406cfeaad80bc19)) by @nilsgstrabo in [#1680](https://github.com/equinor/radix-operator/pull/1680)

- Refactor job status (#1666) - ([16f96d2](https://github.com/equinor/radix-operator/commit/16f96d2a0ae5b91bb7196e9a5aecdcad34b430d7)) by @Richard87 in [#1666](https://github.com/equinor/radix-operator/pull/1666)

- Manage Waiting condition better for radix jobs (#1681) - ([0397e03](https://github.com/equinor/radix-operator/commit/0397e03af0f2f49ce1b2eba089b2712e67eb1947)) by @Richard87 in [#1681](https://github.com/equinor/radix-operator/pull/1681)


## [1.113.0](https://github.com/equinor/radix-operator/compare/v1.112.0..v1.113.0) - 2026-04-21

### 🚀 Features

- Provide git and pipeline info to sub pipelines (#1664) - ([0d61554](https://github.com/equinor/radix-operator/commit/0d61554ee22c8ba80318a220051485887e08d2c4)) by @nilsgstrabo in [#1664](https://github.com/equinor/radix-operator/pull/1664)


## [1.112.0](https://github.com/equinor/radix-operator/compare/v1.111.0..v1.112.0) - 2026-04-14

### 🚀 Features

- Default to using buildkit if unset, and no secrets (#1665) - ([3d9aaa8](https://github.com/equinor/radix-operator/commit/3d9aaa8dd39c137e1e9e11f45c99eda6b3472fe9)) by @Richard87 in [#1665](https://github.com/equinor/radix-operator/pull/1665)


### ⚙️ Miscellaneous Tasks

- *(ci)* Update github workflows to latest version and pin to sha - ([40fd301](https://github.com/equinor/radix-operator/commit/40fd301022480c5abebb18e059d6cb3e9f00295b)) by @sveinpj in [#1656](https://github.com/equinor/radix-operator/pull/1656)


## [1.111.0](https://github.com/equinor/radix-operator/compare/v1.110.2..v1.111.0) - 2026-03-30

### 🚀 Features

- SafeToRestart flag for radix batch jobs (#1652) - ([8639b11](https://github.com/equinor/radix-operator/commit/8639b11600cf0ce2f611245fbd87040c468f6368)) by @Richard87 in [#1652](https://github.com/equinor/radix-operator/pull/1652)


## [1.110.2](https://github.com/equinor/radix-operator/compare/v1.110.1..v1.110.2) - 2026-03-24

### 🐛 Bug Fixes

- *(deps)* Bump the go_modules group across 1 directory with 2 updates (#1644) - ([edfa65d](https://github.com/equinor/radix-operator/commit/edfa65dc7abb97ffc2896af9800f7f03d98ccc2b)) by @dependabot[bot] in [#1644](https://github.com/equinor/radix-operator/pull/1644)


## [1.110.1](https://github.com/equinor/radix-operator/compare/v1.110.0..v1.110.1) - 2026-03-23

### 🐛 Bug Fixes

- *(deps)* Bump github.com/go-git/go-git/v5 from 5.16.0 to 5.16.5 (#1600) - ([eaa0a03](https://github.com/equinor/radix-operator/commit/eaa0a03edff9b6c45b62bf766682fa6002f14acd)) by @dependabot[bot] in [#1600](https://github.com/equinor/radix-operator/pull/1600)

- Update git clone command to handle submodules correctly (#1643) - ([ead74cd](https://github.com/equinor/radix-operator/commit/ead74cd8327e21909a7729cdd9bc1d9b765e1a28)) by @nilsgstrabo in [#1643](https://github.com/equinor/radix-operator/pull/1643)


## [1.110.0](https://github.com/equinor/radix-operator/compare/v1.109.0..v1.110.0) - 2026-03-13

### 🚀 Features

- Upgrade operator to reconcile httproutes and listenersets (#1622) - ([10e9911](https://github.com/equinor/radix-operator/commit/10e99113c6a31028b87c3ddbc5d2d3b57d1fdaa4)) by @nilsgstrabo in [#1622](https://github.com/equinor/radix-operator/pull/1622)


### 🐛 Bug Fixes

- Replace Prometheus Client with the new Dynamic Client (#1602) - ([6de0f52](https://github.com/equinor/radix-operator/commit/6de0f52e3424a44bc54bfd761c06a20ffa4dbea2)) by @Richard87 in [#1602](https://github.com/equinor/radix-operator/pull/1602)

- Upgrade swagger ui (#1620) - ([de900a1](https://github.com/equinor/radix-operator/commit/de900a1acd1ae87ed42b3ea69196a4594278c790)) by @Richard87 in [#1620](https://github.com/equinor/radix-operator/pull/1620)

- Add RBAC rules for httproutes and xlistenersets (#1623) - ([f8cc9e2](https://github.com/equinor/radix-operator/commit/f8cc9e27a8870e25746999615a662a5ec34192b6)) by @nilsgstrabo in [#1623](https://github.com/equinor/radix-operator/pull/1623)

- Remove preload directive from Strict-Transport-Security header (#1625) - ([c39901d](https://github.com/equinor/radix-operator/commit/c39901d2aae44bebaf0c1d0f2de124f26aa461e2)) by @nilsgstrabo in [#1625](https://github.com/equinor/radix-operator/pull/1625)

- Configure network policy egress for gateway API (#1628) - ([af60514](https://github.com/equinor/radix-operator/commit/af6051460b904604bfd0e261751adde44e306ac7)) by @nilsgstrabo in [#1628](https://github.com/equinor/radix-operator/pull/1628)

- Wrap error message in relevant context for deployment (#1631) - ([40cbace](https://github.com/equinor/radix-operator/commit/40cbaceb02b689f350f9fa55eff0cb8fec3a1433)) by @Richard87 in [#1631](https://github.com/equinor/radix-operator/pull/1631)

- Create individual gateway resources for external DNS domains (#1633) - ([29987ea](https://github.com/equinor/radix-operator/commit/29987ea05221f5855c62cba25759ceb74bf25fea)) by @nilsgstrabo in [#1633](https://github.com/equinor/radix-operator/pull/1633)

- Always enable OAuth2 proxy mode if Gateway API is enabled (#1636) - ([9f44dad](https://github.com/equinor/radix-operator/commit/9f44dad2fd9284f688bfdd8f6a9b24bb4b22a525)) by @Richard87 in [#1636](https://github.com/equinor/radix-operator/pull/1636)


## [1.109.0](https://github.com/equinor/radix-operator/compare/v1.108.2..v1.109.0) - 2026-02-23

### 🚀 Features

- Webhook validation for HTTPRoutes (#1605) - ([dee23d5](https://github.com/equinor/radix-operator/commit/dee23d5b299895ed5cb92ef1545a46aeaea88617)) by @jacobsolbergholm in [#1605](https://github.com/equinor/radix-operator/pull/1605)


## [1.108.2](https://github.com/equinor/radix-operator/compare/v1.108.1..v1.108.2) - 2026-02-18

### 🐛 Bug Fixes

- Garbage collect job aux deployment (#1608) - ([22fa053](https://github.com/equinor/radix-operator/commit/22fa0535de95414f8019d7fde46a33eddcb0b7d6)) by @nilsgstrabo in [#1608](https://github.com/equinor/radix-operator/pull/1608)


## [1.108.1](https://github.com/equinor/radix-operator/compare/v1.108.0..v1.108.1) - 2026-02-16

### 🐛 Bug Fixes

- Security fixes, better e2e testing (custom namespace) (#1592) - ([d96ad6f](https://github.com/equinor/radix-operator/commit/d96ad6f2cf8afedc639a274359d47db86460a6ad)) by @Richard87 in [#1592](https://github.com/equinor/radix-operator/pull/1592)

- Restrict environment names (#1601) - ([ee929e7](https://github.com/equinor/radix-operator/commit/ee929e7474365cb9dc12a42c3644efee2b902fac)) by @Richard87 in [#1601](https://github.com/equinor/radix-operator/pull/1601)


### 📚 Documentation

- Update catalog-info.yaml (#1596) - ([4bb64eb](https://github.com/equinor/radix-operator/commit/4bb64ebba983e635404e7e9867b4db5bc8c3d391)) by @emirgens in [#1596](https://github.com/equinor/radix-operator/pull/1596)


### ⚙️ Miscellaneous Tasks

- Update golang mock from old to new maintainer. (#1591) - ([a6de882](https://github.com/equinor/radix-operator/commit/a6de8828ed1195bf18fd4e067becf19d16a93aa3)) by @jacobsolbergholm in [#1591](https://github.com/equinor/radix-operator/pull/1591)


## [1.108.0](https://github.com/equinor/radix-operator/compare/v1.107.1..v1.108.0) - 2026-01-22

### 🚀 Features

- Support oauth2 service in proxy mode (#1561) - ([3eed3b8](https://github.com/equinor/radix-operator/commit/3eed3b8198e0ca762f111f749c4b96b896c849c6)) by @nilsgstrabo in [#1561](https://github.com/equinor/radix-operator/pull/1561)


## [1.107.1](https://github.com/equinor/radix-operator/compare/v1.107.0..v1.107.1) - 2026-01-09

### 🐛 Bug Fixes

- *(deps)* Bump github.com/kedacore/keda/v2 to 2.18.3 and update Go base image to 1.25.5-alpine3.23 (#1573) - ([b91ac4c](https://github.com/equinor/radix-operator/commit/b91ac4c528f9d5998cfc8c34b901c31dd90424a5)) by @nilsgstrabo in [#1573](https://github.com/equinor/radix-operator/pull/1573)


### 📚 Documentation

- Add catalog-info.yaml config file (#1571) - ([4389fd4](https://github.com/equinor/radix-operator/commit/4389fd40ed634cc366a1e3d6d03c53b40a8928e8)) by @emirgens in [#1571](https://github.com/equinor/radix-operator/pull/1571)


## [1.107.0](https://github.com/equinor/radix-operator/compare/v1.106.0..v1.107.0) - 2025-12-18

### 🚀 Features

- Add snippet annotations for the "X-Forwarded" headers. (#1547) - ([2489eb0](https://github.com/equinor/radix-operator/commit/2489eb03412e974e0be8a15cf2d58d90d85dbaa3)) by @jacobsolbergholm in [#1547](https://github.com/equinor/radix-operator/pull/1547)


### 🐛 Bug Fixes

- *(deps)* Bump github.com/expr-lang/expr (#1556) - ([5a58664](https://github.com/equinor/radix-operator/commit/5a586644b68441cb3d73422c169404d4e32663ac)) by @dependabot[bot] in [#1556](https://github.com/equinor/radix-operator/pull/1556)


## [1.106.0](https://github.com/equinor/radix-operator/compare/v1.105.0..v1.106.0) - 2025-12-02

### 🚀 Features

- Extend CRD status with with reconcile state and error (#1518) - ([ff805ee](https://github.com/equinor/radix-operator/commit/ff805ee7fc78130a8fd7b80419d3679a03490a47)) by @nilsgstrabo in [#1518](https://github.com/equinor/radix-operator/pull/1518)


### 🐛 Bug Fixes

- Grant operator access to RadixApplication status - ([a721ec6](https://github.com/equinor/radix-operator/commit/a721ec6f489c7cf02dbb58561b185e64af4370c0)) by @nilsgstrabo in [#1543](https://github.com/equinor/radix-operator/pull/1543)


## [1.105.0](https://github.com/equinor/radix-operator/compare/v1.104.1..v1.105.0) - 2025-11-28

### 🚀 Features

- E2e testing with KIND (#1514) - ([6cc7b29](https://github.com/equinor/radix-operator/commit/6cc7b29f72ee40f8bb4e55e03dca0f474ec2705c)) by @Richard87 in [#1514](https://github.com/equinor/radix-operator/pull/1514)

- Validate RadixApplication in Webhook (#1474) - ([daee0ef](https://github.com/equinor/radix-operator/commit/daee0ef71d7efba8a3f512560d9f3da22a8d2d60)) by @Richard87 in [#1474](https://github.com/equinor/radix-operator/pull/1474)


### ⚙️ Miscellaneous Tasks

- Enhance e2e test setup with configurable parallelism (#1537) - ([9f012f5](https://github.com/equinor/radix-operator/commit/9f012f575272d5f7876b07e4e15e53a086399c31)) by @nilsgstrabo in [#1537](https://github.com/equinor/radix-operator/pull/1537)


## [1.104.1](https://github.com/equinor/radix-operator/compare/v1.104.0..v1.104.1) - 2025-11-17

### 🐛 Bug Fixes

- Bug resolve tags for a commit (#1522) - ([05402f9](https://github.com/equinor/radix-operator/commit/05402f96c1b602e5029345d82639ba49b8f184f1)) by @Richard87 in [#1522](https://github.com/equinor/radix-operator/pull/1522)


## [1.104.0](https://github.com/equinor/radix-operator/compare/v1.103.1..v1.104.0) - 2025-11-07

### 🚀 Features

- Return a more descriptive error message. (#1507) - ([e599811](https://github.com/equinor/radix-operator/commit/e5998112a2d5a2090904ddbdad0019c5d2663d9d)) by @jacobsolbergholm in [#1507](https://github.com/equinor/radix-operator/pull/1507)


### 🐛 Bug Fixes

- Remove environment from radixdeployjob (#1501) - ([26a58af](https://github.com/equinor/radix-operator/commit/26a58afa16f9ed45e01601ad46b8ccade2e2fe76)) by @Richard87 in [#1501](https://github.com/equinor/radix-operator/pull/1501)


## [1.103.1](https://github.com/equinor/radix-operator/compare/v1.103.0..v1.103.1) - 2025-11-06

### 🐛 Bug Fixes

- *(operator)* Record k8s warning event when reconcile fails (#1502) - ([4f46bda](https://github.com/equinor/radix-operator/commit/4f46bda01f54393b8988156535ea661a896b63fc)) by @nilsgstrabo in [#1502](https://github.com/equinor/radix-operator/pull/1502)

- *(refactor)* Change generic type for controller queue (#1495) - ([b089542](https://github.com/equinor/radix-operator/commit/b089542e4e89af3edde1b5cef0175e037932f408)) by @nilsgstrabo in [#1495](https://github.com/equinor/radix-operator/pull/1495)

- Refactor error messages to use %w for wrapping errors (#1504) - ([4887c8e](https://github.com/equinor/radix-operator/commit/4887c8e6398da0ea090e03953223caa33f0064b3)) by @nilsgstrabo in [#1504](https://github.com/equinor/radix-operator/pull/1504)


## [1.103.0](https://github.com/equinor/radix-operator/compare/v1.102.2..v1.103.0) - 2025-11-04

### 🚀 Features

- Introduce a securityContext section with a runAsUser property. (#1455) - ([f2f7539](https://github.com/equinor/radix-operator/commit/f2f7539cb3b37e2e0407ce714ec937fcecce9755)) by @jacobsolbergholm in [#1455](https://github.com/equinor/radix-operator/pull/1455)


### 🐛 Bug Fixes

- Remove deprecated environment variables and constants from deployment configuration (#1489) - ([0179877](https://github.com/equinor/radix-operator/commit/017987727ad3973a1893bb3b4f3ad6d7c2f42204)) by @nilsgstrabo in [#1489](https://github.com/equinor/radix-operator/pull/1489)

- Dont marshall empty fields (#1493) - ([c74161c](https://github.com/equinor/radix-operator/commit/c74161cbd7e387a21acfd8defd0a93dd6d294520)) by @Richard87 in [#1493](https://github.com/equinor/radix-operator/pull/1493)


## New Contributors ❤️

* @jacobsolbergholm made their first contribution in [#1455](https://github.com/equinor/radix-operator/pull/1455)
## [1.102.2](https://github.com/equinor/radix-operator/compare/v1.102.1..v1.102.2) - 2025-10-23

### 🐛 Bug Fixes

- Remove clusterActiveEgressIps handling from configuration and tests (#1481) - ([d5397e4](https://github.com/equinor/radix-operator/commit/d5397e4d1a79a81e574a4a4181392b0e519afd87)) by @nilsgstrabo in [#1481](https://github.com/equinor/radix-operator/pull/1481)


## [1.102.1](https://github.com/equinor/radix-operator/compare/v1.102.0..v1.102.1) - 2025-10-21

### 🐛 Bug Fixes

- Pipeline runner memory limit (hotfix) (#1476) - ([06f1b30](https://github.com/equinor/radix-operator/commit/06f1b30189d65784a087bbf7c12b6aed18ca9b14)) by @Richard87 in [#1476](https://github.com/equinor/radix-operator/pull/1476)


## [1.102.0](https://github.com/equinor/radix-operator/compare/v1.101.0..v1.102.0) - 2025-10-15

### 🚀 Features

- Integrate code from radix-velero-plugin repo - ([e724ebc](https://github.com/equinor/radix-operator/commit/e724ebc0783b50bdb7bf019062adfa4ffd4f5d28)) by @nilsgstrabo in [#1454](https://github.com/equinor/radix-operator/pull/1454)

- Integrate code from radix-job-scheduler - ([490054d](https://github.com/equinor/radix-operator/commit/490054d1fe5655121ae8fe83b0df640fe69a1161)) by @nilsgstrabo in [#1461](https://github.com/equinor/radix-operator/pull/1461)

- Remove restored status handling from various components (#1467) - ([c392160](https://github.com/equinor/radix-operator/commit/c3921602d388297a52fc02e9f2ceef1432991164)) by @nilsgstrabo in [#1467](https://github.com/equinor/radix-operator/pull/1467)


### 🐛 Bug Fixes

- Set zerolog default context logger to prevent silent nil pointer panic - ([2854226](https://github.com/equinor/radix-operator/commit/2854226ffa4186dec87e03ea29cc293e9ec3d87b)) by @nilsgstrabo in [#1458](https://github.com/equinor/radix-operator/pull/1458)

- Remove velero-plugin package - ([06c820e](https://github.com/equinor/radix-operator/commit/06c820eead22be3a2f587c471dee6e44527583a2)) by @nilsgstrabo in [#1465](https://github.com/equinor/radix-operator/pull/1465)


## [1.101.0](https://github.com/equinor/radix-operator/compare/v1.100.0..v1.101.0) - 2025-09-18

### 🚀 Features

- Allow multiple platform user groups - ([66814c4](https://github.com/equinor/radix-operator/commit/66814c4abe00d8507a6ca354338388258eac33de)) by @nilsgstrabo in [#1444](https://github.com/equinor/radix-operator/pull/1444)


### ⚙️ Miscellaneous Tasks

- Remove rr-test.yaml (#1442) - ([16307e5](https://github.com/equinor/radix-operator/commit/16307e54fc524be8966aafe8f0bc8eb7cb884acd)) by @nilsgstrabo in [#1442](https://github.com/equinor/radix-operator/pull/1442)

- Remove deprecated build-push workflow - ([2b2ed03](https://github.com/equinor/radix-operator/commit/2b2ed034cdaa5162c6d31f11608645298d206d89)) by @nilsgstrabo in [#1447](https://github.com/equinor/radix-operator/pull/1447)


## [1.100.0](https://github.com/equinor/radix-operator/compare/v1.88.6..v1.100.0) - 2025-09-11

### 🚀 Features

- *(ci)* Configure new release workflows - ([d47633d](https://github.com/equinor/radix-operator/commit/d47633d05dc8bb6774f23c1f6feae9dad42bf2e4)) by @nilsgstrabo in [#1435](https://github.com/equinor/radix-operator/pull/1435)


## New Contributors ❤️

* @github-actions[bot] made their first contribution in [#1438](https://github.com/equinor/radix-operator/pull/1438)
## [1.88.6](https://github.com/equinor/radix-operator/compare/v1.88.5..v1.88.6) - 2025-09-09

### 🐛 Bug Fixes

- *(chart)* Use ghcr.io for acr and buildkit builder images (#1433) - ([5597832](https://github.com/equinor/radix-operator/commit/5597832d30304912991cf7023bb3463afadf05b7)) by @nilsgstrabo in [#1433](https://github.com/equinor/radix-operator/pull/1433)


## [1.88.5](https://github.com/equinor/radix-operator/compare/v1.88.2..v1.88.5) - 2025-09-08

### 🚀 Features

- Manage all image tags in helm chart (#1419) - ([a7bd807](https://github.com/equinor/radix-operator/commit/a7bd807080534a7daf5906298e6ca7e20c40c148)) by @Richard87 in [#1419](https://github.com/equinor/radix-operator/pull/1419)


### 🐛 Bug Fixes

- Remove hack and sync radix-app-id to all apps (#1429) - ([2acea13](https://github.com/equinor/radix-operator/commit/2acea13a3f5b1f5617fe6848510c136816e15b46)) by @Richard87 in [#1429](https://github.com/equinor/radix-operator/pull/1429)


## [1.88.2](https://github.com/equinor/radix-operator/compare/v1.88.1..v1.88.2) - 2025-09-04

### 🐛 Bug Fixes

- Git group read access for acr build tasks (#1425) - ([e4eb87f](https://github.com/equinor/radix-operator/commit/e4eb87fdd70880253a19617ef47bc93cc7b7fcc0)) by @Richard87 in [#1425](https://github.com/equinor/radix-operator/pull/1425)


## [1.88.1](https://github.com/equinor/radix-operator/compare/v1.87.4..v1.88.1) - 2025-09-02

### 🚀 Features

- Remove unnessecary init containers (nslookup/chmod) (#1420) - ([f7a6952](https://github.com/equinor/radix-operator/commit/f7a6952b28590429261acdafaa258453bbea72d4)) by @Richard87 in [#1420](https://github.com/equinor/radix-operator/pull/1420)


### 🐛 Bug Fixes

- Rename radix-operator folder (#1418) - ([d235ea4](https://github.com/equinor/radix-operator/commit/d235ea49c979926ac3a152be770c17322c02fa6d)) by @Richard87 in [#1418](https://github.com/equinor/radix-operator/pull/1418)

- Correct umask (#1422) - ([5cc968a](https://github.com/equinor/radix-operator/commit/5cc968a9ec655e19ea7d0617594e7af19c52c69e)) by @Richard87 in [#1422](https://github.com/equinor/radix-operator/pull/1422)


### ⚙️ Miscellaneous Tasks

- Bump chart version (#1423) - ([c667fcc](https://github.com/equinor/radix-operator/commit/c667fccec1bd743bb391c0cd7c8c7be7e8a7adea)) by @Richard87 in [#1423](https://github.com/equinor/radix-operator/pull/1423)


## [1.87.4](https://github.com/equinor/radix-operator/compare/v1.87.1..v1.87.4) - 2025-08-19

### 🚀 Features

- Replace bitnami/redis image (#1410) - ([5f883d9](https://github.com/equinor/radix-operator/commit/5f883d929248f10e701c95871f7deb94a50b15d8)) by @Richard87 in [#1410](https://github.com/equinor/radix-operator/pull/1410)

- Add option to disable request buffering (#1412) - ([1b7b92d](https://github.com/equinor/radix-operator/commit/1b7b92db5297c2b5e68768deedb728305be24cac)) by @Richard87 in [#1412](https://github.com/equinor/radix-operator/pull/1412)


### 🐛 Bug Fixes

- Missing ServeMonitors for Radix jobs (#1407) - ([8b874ff](https://github.com/equinor/radix-operator/commit/8b874ffc00bb0948af19dcbb60e4c013ac5bdd9e)) by @satr in [#1407](https://github.com/equinor/radix-operator/pull/1407)


## [1.87.1](https://github.com/equinor/radix-operator/compare/v1.87.0..v1.87.1) - 2025-07-30

### 🚀 Features

- Radix Deployment activated alert - ([d2bec21](https://github.com/equinor/radix-operator/commit/d2bec212ddf35ca4079d0f9203df7a340962bac8)) by @satr in [#1404](https://github.com/equinor/radix-operator/pull/1404)


## [1.87.0](https://github.com/equinor/radix-operator/compare/v1.86.1..v1.87.0) - 2025-07-18

### 🚀 Features

- Supported command and args in Radix jobs - ([0154bdc](https://github.com/equinor/radix-operator/commit/0154bdc374ff774a0bee0f9a36eca61c546b184d)) by @satr in [#1400](https://github.com/equinor/radix-operator/pull/1400)


## [1.86.1](https://github.com/equinor/radix-operator/compare/v1.86.0..v1.86.1) - 2025-07-17

### 🐛 Bug Fixes

- Make authentication in servicebus trigger optional (#1399) - ([fd00937](https://github.com/equinor/radix-operator/commit/fd00937efe32fe9a1be037c8718d4e9f74d8a144)) by @satr in [#1399](https://github.com/equinor/radix-operator/pull/1399)


## [1.86.0](https://github.com/equinor/radix-operator/compare/v1.85.1..v1.86.0) - 2025-07-15

### 🚀 Features

- Extended Radix scheduled jobs with image and variables - ([346cecf](https://github.com/equinor/radix-operator/commit/346cecf65a7a6fa4970e3ddff59d2b05588abf75)) by @satr in [#1397](https://github.com/equinor/radix-operator/pull/1397)


## [1.85.1](https://github.com/equinor/radix-operator/compare/v1.85.0..v1.85.1) - 2025-07-08

### 🐛 Bug Fixes

- Define pull image secrets for webhook and operator (#1394) - ([b5833cf](https://github.com/equinor/radix-operator/commit/b5833cf3ad6cac264fade830bd456b373538eb9f)) by @Richard87 in [#1394](https://github.com/equinor/radix-operator/pull/1394)


## [1.85.0](https://github.com/equinor/radix-operator/compare/v1.84.0..v1.85.0) - 2025-07-07

### 🚀 Features

- Add Admission webhook (#1385) - ([26d9cba](https://github.com/equinor/radix-operator/commit/26d9cbaf874b180f76f18b032a3c6b4d1aa8e8ca)) by @Richard87 in [#1385](https://github.com/equinor/radix-operator/pull/1385)


## [1.82.0](https://github.com/equinor/radix-operator/compare/v1.81.2..v1.82.0) - 2025-06-17

### 🚀 Features

- Add Radix AppID to components, jobs, batch jobs (#1379) - ([d94291f](https://github.com/equinor/radix-operator/commit/d94291ff3267ba9aa1e77da7f2b75b90f90187d1)) by @Richard87 in [#1379](https://github.com/equinor/radix-operator/pull/1379)


### 🐛 Bug Fixes

- Use correct radixjob name in label (#1375) - ([5c804b0](https://github.com/equinor/radix-operator/commit/5c804b0f99e9c4e0d8e563b7eeb9fd8911d5cd86)) by @Richard87 in [#1375](https://github.com/equinor/radix-operator/pull/1375)

- Use go-git checkout with force: true to discard local changes (#1376) - ([ebee1ad](https://github.com/equinor/radix-operator/commit/ebee1ad2391de914594c9f5805bd8fb56fae8783)) by @nilsgstrabo in [#1376](https://github.com/equinor/radix-operator/pull/1376)

- Check that before commit exists before diff with current commit - ([c05ee21](https://github.com/equinor/radix-operator/commit/c05ee218bce2a374220687c1ee5672d4557203e8)) by @nilsgstrabo

- Verify "before commit" exist when determining changed component in build-deploy pipelinne - ([4ef64e8](https://github.com/equinor/radix-operator/commit/4ef64e8cf9b3c51466efb9faee49ab0e29a2c41e)) by @nilsgstrabo in [#1378](https://github.com/equinor/radix-operator/pull/1378)


## [1.81.1](https://github.com/equinor/radix-operator/compare/v1.81.0..v1.81.1) - 2025-06-02

### 🐛 Bug Fixes

- Pipeline runner must checkout the specified commit instead of branch when cloning (#1370) - ([c883f3f](https://github.com/equinor/radix-operator/commit/c883f3f1761c19bbedf810cf81b26ac1c317ad1b)) by @nilsgstrabo in [#1370](https://github.com/equinor/radix-operator/pull/1370)


## [1.81.0](https://github.com/equinor/radix-operator/compare/v1.80.1..v1.81.0) - 2025-05-26

### 🐛 Bug Fixes

- Unable to promote RD when imageTagName is missing in target environment (#1363) - ([58e0dde](https://github.com/equinor/radix-operator/commit/58e0dde91f4d7d5a949f32fbd6df8ccd839e6732)) by @nilsgstrabo in [#1363](https://github.com/equinor/radix-operator/pull/1363)


## [1.80.1](https://github.com/equinor/radix-operator/compare/v1.80.0..v1.80.1) - 2025-05-20

### 🐛 Bug Fixes

- Remove unused image tags from RadixJob spec (#1358) - ([1f383a8](https://github.com/equinor/radix-operator/commit/1f383a89b395fa8c9c267656822e0b9c021e89f4)) by @Richard87 in [#1358](https://github.com/equinor/radix-operator/pull/1358)


## [1.79.1](https://github.com/equinor/radix-operator/compare/v1.79.0..v1.79.1) - 2025-05-09

### 🐛 Bug Fixes

- Unable to promote RD when imageTagName is missing in target environment (#1353) - ([c49b583](https://github.com/equinor/radix-operator/commit/c49b5835fb805300dfc5ca5e10173ce9c3814d5f)) by @nilsgstrabo in [#1353](https://github.com/equinor/radix-operator/pull/1353)


## [1.79.0](https://github.com/equinor/radix-operator/compare/v1.78.4..v1.79.0) - 2025-05-08

### 🐛 Bug Fixes

- Set memory and cpu requirements for pipeline-runner (#1346) - ([3462ab2](https://github.com/equinor/radix-operator/commit/3462ab235dff6c7c3740c78edb2c4acec0733b45)) by @Richard87 in [#1346](https://github.com/equinor/radix-operator/pull/1346)

- Remove extra indentation in chart template causing install to fail (#1356) - ([fbb099e](https://github.com/equinor/radix-operator/commit/fbb099e7ca8a5a7049d09c07a7e2b31084e1a743)) by @nilsgstrabo in [#1356](https://github.com/equinor/radix-operator/pull/1356)


## [1.78.4](https://github.com/equinor/radix-operator/compare/v1.78.1..v1.78.4) - 2025-05-05

### 🚀 Features

- Git clone without blobs (#1343) - ([f57c63a](https://github.com/equinor/radix-operator/commit/f57c63a1090700c8d88584d1685c416326a92917)) by @Richard87 in [#1343](https://github.com/equinor/radix-operator/pull/1343)


### 🐛 Bug Fixes

- Create a full clone (reverts sparse clone) (#1344) - ([098a354](https://github.com/equinor/radix-operator/commit/098a354522463e00fe13f1310e3607bdfe2c7bde)) by @Richard87 in [#1344](https://github.com/equinor/radix-operator/pull/1344)


### ⚙️ Miscellaneous Tasks

- Replace deprecated kubeutil.ApplySecret (#1342) - ([858e31c](https://github.com/equinor/radix-operator/commit/858e31cbdf4604612789d3cf324985d476b7fdde)) by @nilsgstrabo in [#1342](https://github.com/equinor/radix-operator/pull/1342)


## [1.77.0](https://github.com/equinor/radix-operator/compare/v1.76.2..v1.77.0) - 2025-04-14

### 🚀 Features

- Add field proxy buffer size to networkingresspublic in radixapplication (#1330) - ([6b073ac](https://github.com/equinor/radix-operator/commit/6b073ac75fd27faadf1e234a1ca2672024247be7)) by @nilsgstrabo in [#1330](https://github.com/equinor/radix-operator/pull/1330)


### ⚙️ Miscellaneous Tasks

- Update to go 1.24 and bump dependencies (#1328) - ([1928d6a](https://github.com/equinor/radix-operator/commit/1928d6afa01a34248ce43e076e9c6a9d892ed6fe)) by @nilsgstrabo in [#1328](https://github.com/equinor/radix-operator/pull/1328)


## [1.72.4](https://github.com/equinor/radix-operator/compare/v1.72.2..v1.72.4) - 2025-02-24

### 💼 Other

- Set max memory cache for streaming (#1297) - ([5296fec](https://github.com/equinor/radix-operator/commit/5296fecd1dfa8b8acd0cb01c7f85050bc148d2bf)) by @nilsgstrabo in [#1297](https://github.com/equinor/radix-operator/pull/1297)


## [1.68.0](https://github.com/equinor/radix-operator/compare/v1.67.0..v1.68.0) - 2024-12-11

### 🚀 Features

- Add Healtchchecks to RadixConfig - ([aa123c4](https://github.com/equinor/radix-operator/commit/aa123c413e98c02081fde905ea87a9ad4afebf42)) by @Richard87


## [1.66.3](https://github.com/equinor/radix-operator/compare/v1.66.0..v1.66.3) - 2024-11-22

### 🚀 Features

- Add radixdeployment crd (#1221) - ([35871e6](https://github.com/equinor/radix-operator/commit/35871e6a4334ac8d820c9374adba0bcc86549898)) by @Richard87 in [#1221](https://github.com/equinor/radix-operator/pull/1221)

- Add 503 annotation to all ingresses to capture 503 errors and show nice page (#1224) - ([4b44992](https://github.com/equinor/radix-operator/commit/4b4499247d1b3df3dab30f1c58b3dfa7797f3fda)) by @Richard87 in [#1224](https://github.com/equinor/radix-operator/pull/1224)


## [1.34.1](https://github.com/equinor/radix-operator/compare/v1.34.0..v1.34.1) - 2023-03-13

### 💼 Other

- Add empty string enum for non-pointer strings - ([b2874a6](https://github.com/equinor/radix-operator/commit/b2874a6f584dfc7e8c7bf8753264ca4de3387190)) by @nilsgstrabo


## [1.5.21](https://github.com/equinor/radix-operator/compare/v1.5.20..v1.5.21) - 2020-09-02

### 💼 Other

- Fix limitrange defined for app namespaces (#475) - ([b987e2a](https://github.com/equinor/radix-operator/commit/b987e2abcf10426c04793224411a8dd44aa21672)) by @keaaa in [#475](https://github.com/equinor/radix-operator/pull/475)


## [1.5.20](https://github.com/equinor/radix-operator/compare/v1.5.18..v1.5.20) - 2020-08-27

### 💼 Other

- Default resources reported when empty - ([e095d8d](https://github.com/equinor/radix-operator/commit/e095d8d2dd01e05555ee7b743a213be96fd0087d)) by @keaaa in [#468](https://github.com/equinor/radix-operator/pull/468)

- Update limitrange (#471) - ([e6f79b8](https://github.com/equinor/radix-operator/commit/e6f79b87c826cf7bfe2f9d0df5889b50fbe4b4a7)) by @keaaa in [#471](https://github.com/equinor/radix-operator/pull/471)


## [1.5.4](https://github.com/equinor/radix-operator/compare/v1.5.3..v1.5.4) - 2020-03-26

### 💼 Other

- Include apply radixconfig step in pipeline (#416) - ([4afd14b](https://github.com/equinor/radix-operator/commit/4afd14b86e501d17d8caba268d5aace0d7fd2334)) by @keaaa in [#416](https://github.com/equinor/radix-operator/pull/416)


## [1.4.4](https://github.com/equinor/radix-operator/compare/v1.4.3..v1.4.4) - 2020-03-03

### 💼 Other

- Changed creator to triggeredby (#403) - ([317b3a3](https://github.com/equinor/radix-operator/commit/317b3a3b8a1ef246893dc044304a7e37586fa55a)) by @keaaa in [#403](https://github.com/equinor/radix-operator/pull/403)


## [1.3.0](https://github.com/equinor/radix-operator/compare/v1.0.3..v1.3.0) - 2019-11-19

### 💼 Other

- Update rbac rules (#351) - ([e9a4d11](https://github.com/equinor/radix-operator/commit/e9a4d112c010355cc41d324b41181ed166eeb74d)) by @keaaa in [#351](https://github.com/equinor/radix-operator/pull/351)

- Fix order of private image hub transactions (#353) - ([c2194e6](https://github.com/equinor/radix-operator/commit/c2194e6b4dda8987fd7e2e9ee1ed0425e76101df)) by @keaaa in [#353](https://github.com/equinor/radix-operator/pull/353)


## [1.0.3](https://github.com/equinor/radix-operator/compare/v1.0.0..v1.0.3) - 2019-11-14

### 💼 Other

- Support private image hub - ([f2b6420](https://github.com/equinor/radix-operator/commit/f2b642050b2c643423641cd97abb5fc95a698b57)) by @keaaa in [#347](https://github.com/equinor/radix-operator/pull/347)


## [1.0.0](https://github.com/equinor/radix-operator/compare/v/1.2.0..v1.0.0) - 2019-10-28

### 💼 Other

- Update chart - ([abf42ef](https://github.com/equinor/radix-operator/commit/abf42ef66bf5b8c746ca4962930e59561d2b01b0)) by @StianOvrevage

- Ra validation on pipeline startup - ([d70b339](https://github.com/equinor/radix-operator/commit/d70b33935d8235e1efc26fe7604bb6e65758f8c3)) by @kjellerik

- Rename component secret name - ([990a3ad](https://github.com/equinor/radix-operator/commit/990a3ad6c83f89c1370d45ee6bd9a41e470de23f)) by @kjellerik

- Rename component secret name - ([2551db4](https://github.com/equinor/radix-operator/commit/2551db46d885e2c3591514a098687ba438e22cc7)) by @kjellerik

- Include dnsappalias to radixconfig - ([bec0b19](https://github.com/equinor/radix-operator/commit/bec0b199edab0ae9c70e45f5a72f3cd8215c301a)) by @kjellerik

- App url alias support - ([5256df3](https://github.com/equinor/radix-operator/commit/5256df3f15c662d54db45ed873826436dd6e2870)) by @kjellerik

- Adding spec for yaml serializing - ([91edd2b](https://github.com/equinor/radix-operator/commit/91edd2bf7c3b69798b9c3f2e28073d239e606a4f)) by @kjellerik

- Refactored deploy ingress handler - ([60ae902](https://github.com/equinor/radix-operator/commit/60ae9026c9a1a03023b096ec79ead9a8f2c78d6b)) by @kjellerik

- Url app alias moved to env variable - ([3dc3cde](https://github.com/equinor/radix-operator/commit/3dc3cdeccd282721dc43ebaf89254c31ac85e72b)) by @kjellerik

- Incl env variable in helm chart - ([9e6aedc](https://github.com/equinor/radix-operator/commit/9e6aedc8bce742d42a5d106b681e996b810e4e92)) by @kjellerik

- Fix incorrect prometheusName - ([55c5a8e](https://github.com/equinor/radix-operator/commit/55c5a8e7f893bcb243206443ac60999f505e9e31)) by @StianOvrevage

- Stricter validation of req resource values - ([192efd0](https://github.com/equinor/radix-operator/commit/192efd089d1dc785b63a9213a02cb9ceb206a234)) by @kjellerik

- Documentation updated - ([c2b5358](https://github.com/equinor/radix-operator/commit/c2b53580d7d03735bea0d13dbf973859baa72842)) by @kjellerik

- Change kaniko shapshotMode - ([9e6e866](https://github.com/equinor/radix-operator/commit/9e6e866ba4016bc1bb532b3a6b079b7dfbe4c02a)) by @kjellerik

- Adds timestamp to build job name - ([83e4bd3](https://github.com/equinor/radix-operator/commit/83e4bd3234ff35c966e892c92fcdf12d9a8e8ed8)) by @kjellerik

- Pod security for apps enforced by operator - ([e2900e6](https://github.com/equinor/radix-operator/commit/e2900e625d6b64ce4061dd767a16aa5ce473e605)) by @kjellerik

- Fix typos - ([ecc6ada](https://github.com/equinor/radix-operator/commit/ecc6ada41346ed06cf90a382276ab8ae278dd422)) by @kjellerik

- Disable runAsNonRoot and runAsUser, ruined webconsole - ([d7306dd](https://github.com/equinor/radix-operator/commit/d7306dd7342fe596103ce41065d77c26370af047)) by @kjellerik

- Clone app wildcard (#157) - ([ed7c39f](https://github.com/equinor/radix-operator/commit/ed7c39f3ea8076e72d2b24ce4ed3c4f6ec21c680)) by @ingeknudsen in [#157](https://github.com/equinor/radix-operator/pull/157)

- Force ssl redirect on ingresses - ([d4c220f](https://github.com/equinor/radix-operator/commit/d4c220f9f180047e25a8f7035a16ee406ea8d6c6)) by @kjellerik

- Fix app alias certificate - ([282a4ed](https://github.com/equinor/radix-operator/commit/282a4ed9618e8b2aadd0637aaa95761237a0ba8a)) by @kjellerik

- Network policy appied on deploy - ([25f7584](https://github.com/equinor/radix-operator/commit/25f758494dadd75142dadf65cb8fdfde06294b7e)) by @keaaa in [#206](https://github.com/equinor/radix-operator/pull/206)

- Build and build-deploy pipeline - ([ba1040b](https://github.com/equinor/radix-operator/commit/ba1040b45a95d7cc779ac37adddf2fde8e41d0d6)) by @keaaa in [#218](https://github.com/equinor/radix-operator/pull/218)

- Deny users creating k8s jobs - ([39f7d4b](https://github.com/equinor/radix-operator/commit/39f7d4b524d94ada51267c98f4962abad475f0ff)) by @keaaa in [#222](https://github.com/equinor/radix-operator/pull/222)

- Pipeline watches instead of pulling build status - ([f876b1b](https://github.com/equinor/radix-operator/commit/f876b1b377dcbaec5e0790140e58c9019d511944)) by @keaaa in [#228](https://github.com/equinor/radix-operator/pull/228)

- Measure requests and latency towards k8s api - ([731c5a3](https://github.com/equinor/radix-operator/commit/731c5a3d906f724994fdcd4891c6239d0658c724)) by @keaaa in [#229](https://github.com/equinor/radix-operator/pull/229)

- Fixed issue when config was not set - ([3372aa4](https://github.com/equinor/radix-operator/commit/3372aa46dab46374a6ea16d1397aca5751a30c57)) by @kjellerik

- Remove unused clusterroles - ([4126557](https://github.com/equinor/radix-operator/commit/412655752fb1222be6a901f885d68c89a565ff1e)) by @keaaa in [#248](https://github.com/equinor/radix-operator/pull/248)

- Radix operator with own role - ([6a5500a](https://github.com/equinor/radix-operator/commit/6a5500a8b4d770ba848f0e58fb8f8e65bbdbacb3)) by @keaaa in [#256](https://github.com/equinor/radix-operator/pull/256)

- Expose active cluster url as env var (#266) - ([d66ff2e](https://github.com/equinor/radix-operator/commit/d66ff2e3bb26254da61b3c88f3e67f70d97a52c5)) by @keaaa in [#266](https://github.com/equinor/radix-operator/pull/266)

- Introduce status on radix deployment (#269) - ([338c698](https://github.com/equinor/radix-operator/commit/338c698111b198f6e3a22ea523cfd215b6735112)) by @keaaa in [#269](https://github.com/equinor/radix-operator/pull/269)

- Dns alias handled on promotion (#270) - ([460fe05](https://github.com/equinor/radix-operator/commit/460fe055ad1dee634716e6679ecb2bee7cc08182)) by @keaaa in [#270](https://github.com/equinor/radix-operator/pull/270)

- Deny users creating k8s jobs - ([4f3f580](https://github.com/equinor/radix-operator/commit/4f3f58089230daceab5d8b28e115e1179a63d9d2)) by @keaaa in [#223](https://github.com/equinor/radix-operator/pull/223)

- Remove unused clusterroles - ([9bcab06](https://github.com/equinor/radix-operator/commit/9bcab06783d3182fe3c9f22f3bd8a8ab0ae1c9dc)) by @keaaa in [#249](https://github.com/equinor/radix-operator/pull/249)

- Set resource request/limits in chart (#320) - ([211220f](https://github.com/equinor/radix-operator/commit/211220ff1d83a6a506f27921c38329b043fc8bc9)) by @keaaa in [#320](https://github.com/equinor/radix-operator/pull/320)

- Set resource request/limits in chart - ([5d2c6d9](https://github.com/equinor/radix-operator/commit/5d2c6d9a5c45df1b41c4203be1e01c175fd58664)) by @keaaa in [#322](https://github.com/equinor/radix-operator/pull/322)


## [/1.0.0] - 2018-07-02

## New Contributors ❤️

* @jonaspetersorensen made their first contribution in [#43](https://github.com/equinor/radix-operator/pull/43)
* @thezultimate made their first contribution
* @ made their first contribution in [#42](https://github.com/equinor/radix-operator/pull/42)
* @FrodeHus made their first contribution
* @nemzes made their first contribution
<!-- generated by git-cliff -->
