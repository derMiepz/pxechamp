// The last ones of the old catalogue of Microsoft's Media Creation Tool (go.microsoft.com/fwlink/?LinkId=841361),
// 22H2: the support has ended, so there are no newer ones to look for. The files come over plain HTTP and the catalogue
// has a SHA-1 only. The SHA-256 of the English one is ours, of the file with that SHA-1.
const files = { // the folder and the SHA-1
  "ar-sa": ["39d366c6-bb66-4938-9a78-0670eda8304d", "2119ef0efd432f98cdccdf525cd17fcceacef111"],
  "bg-bg": ["21679c3a-71b6-4f85-9b77-2cb3325c5596", "833e42d96e91b43f4ab6f4dc0fea423d78ce6564"],
  "cs-cz": ["201c0048-0542-4bd1-bacc-6ea520052536", "0ebc5f6425a4e228fab66ac39d92ac5f5521d3f1"],
  "da-dk": ["b509821a-eba2-4ba8-98aa-3414b6471f5e", "ce7fd73832d4fdc887ad62d9db77fe0fccaf4f39"],
  "de-de": ["9596877d-e4c2-4468-b71d-da7627caf104", "b8332df31569a04be07693f0c80afefbee5f15cb"],
  "el-gr": ["d8b7f569-0db4-4039-aaed-d4cb64cc6c36", "9539463d1b8d5b0b027c1a6ddf34734717524cbd"],
  "en-gb": ["c8ba26f0-72f8-44df-80df-cfad71e9abeb", "ba23ba79807a76f4efb922e639c3aba2e4bf889f"],
  "en-us": ["f7d48c2e-eb2c-4f13-97e1-45a08c90bcfe", "e35f49be74010d22e1bf9d2f200e48f3f7fd0a66"],
  "es-es": ["f257630d-382d-414a-bdd8-99d2b6ef9c38", "5ed5af0d0e5b3523cb649b40f1bf9c5d45ad6aab"],
  "es-mx": ["829390eb-6e1c-4c3b-a86d-9cfe1d2e3daa", "89a518e26b04885b172242f84debd953745e185c"],
  "et-ee": ["94843927-e06b-4be7-8825-46989f26d7a4", "a5efc51aa6cf7003d4c87737600e097bc4d2569e"],
  "fi-fi": ["9c1da917-dc7f-47a8-81fe-97344d254de8", "f0a6fdbd471f13b009aa03d4e2d95da8d25d6a8a"],
  "fr-ca": ["ba9f4677-1dff-4286-bf73-8b03476cf5d8", "d035018417af686fc854850966e22cc89b4f1336"],
  "fr-fr": ["46aa3f45-b934-4249-8b84-60970767fb82", "ff42440eb62695fbabeac9111099a59b561a87f1"],
  "he-il": ["7d23c7a4-4358-4df0-a976-c9855c142347", "cebc14234c779670c1bfcf56f6638bc148eb1153"],
  "hr-hr": ["9b08d510-ad85-4fd4-9b98-494844767b8c", "30f335514dd4a98ebd3905f8e6105a855075ced8"],
  "hu-hu": ["d961ba80-ae53-4496-95e6-adbbc4609723", "05b54d9118597832ab0d16db7d97c1af1d7471cd"],
  "it-it": ["562507fc-4cbb-4a8c-a350-7a2d6a7f949a", "f69dd8994b155b7c326f2f55d5fb04e9493d7cdb"],
  "ja-jp": ["6e1da015-60be-4792-9fbe-eb24a9196c8d", "45caa35f121edbf5e96b09ad999053d288afa25c"],
  "ko-kr": ["49b275b7-dcce-4e80-acdf-f925debb0dae", "a39fb6ff19f14ed12f0a274adb4982c7374981ab"],
  "lt-lt": ["b14a1dec-9d12-496d-8573-2f7c9dd5dd22", "daaf51acc44e13894e91c7914564c092bc379ef7"],
  "lv-lv": ["7457ba79-b722-4d81-be01-e85827456bf8", "26955c8e70a2971ae431d7703d7e670389428f9b"],
  "nb-no": ["cbe010a5-a624-4f71-80ec-526d67e2a12b", "a16442801ec13981abe8dd4acb0afc4cbf37579e"],
  "nl-nl": ["054a32d4-2de0-4eed-b1f5-9a6d9f5ab8c0", "f04eca591c447dc2929a93c94b5707662d6b5154"],
  "pl-pl": ["8c1099f7-5d3e-49e1-9371-3b64d9b03fae", "3eb231e1fb4795a977113251790379182ca0f745"],
  "pt-br": ["da057c67-60d0-4884-81dc-9817dafba10c", "5d07b26c08683668715f4afff41a578bc39e72a4"],
  "pt-pt": ["b18aa3b3-6a2a-4b92-baba-17a48fac28ec", "1798e2e2352516a261a61dbb84c71047aea45f6f"],
  "ro-ro": ["a9d84bcb-e2ac-48d6-abdd-0593bf48c311", "72e61f2d32539ad4a6efb0895ff6395e07897009"],
  "ru-ru": ["63b2b0d8-293f-47fb-a60d-793e2b2480c2", "22a4167e3814e33bcb6f5757e62f2ba9c3d5c5e6"],
  "sk-sk": ["686d4c7c-15c3-480c-af23-0866f02a05c6", "58b5d832727db7225f9998835f2316ecee5ce0bc"],
  "sl-si": ["8e357a7a-e3a5-47bc-ac20-05129f603c4f", "0f1a4a2c5ab3b5025e159dd83064e872e5368d48"],
  "sr-latn-rs": ["1059e6b1-028e-4a47-ae87-7e28b6a74c58", "382e9724230b5782321894ef616ade107bda54eb"],
  "sv-se": ["87fe14cb-3b0e-454d-9328-7bc11841842c", "2e662f8dc692fd8a2b5b5a8452997503206f7e8f"],
  "th-th": ["e9cb521e-49a2-4659-a348-404e6c8f3fab", "a8c4567e5abdbe14edd43b2c90e0af1e8a25c2f6"],
  "tr-tr": ["b10c0e03-7b42-424b-a7fe-4905ab5dedc7", "93b697ff8e6f2bc0d8a72ec39bbd91e87a55bb20"],
  "uk-ua": ["26a80973-49ac-4fde-9f86-fbb072abfb84", "bfc2015c5b40b52fffe8d117223e2f6a146cc64e"],
  "zh-cn": ["04dcfb20-5583-43e7-8be1-30501b0a1c6e", "b4c440e96bd81efc6245d5fcc4682440d738e51a"],
  "zh-tw": ["e626eb96-8ce0-42ab-9fa9-65ae5d822e5c", "774822a2d313b1c201eca813fdef987dd9c354e9"],
};

function resolve(picked, installed, language) {
  const [folder, sha1] = files[language];
  const file = {
    version: "19045.3803" + (language === "en-us" ? "" : "-" + language),
    url: "http://dl.delivery.mp.microsoft.com/filestreamingservice/files/" + folder +
      "/19045.3803.231204-0204.22h2_release_svc_refresh_CLIENTCONSUMER_RET_x64FRE_" + language + ".esd",
    name: "install.esd",
  };
  if (language === "en-us") file.sha256 = "0c8cc284d29d6b9bee19daa3fbb7bafd7536d98069c2cd0cc7055e2703eda7e9";
  else file.sha1 = sha1;
  return file;
}
