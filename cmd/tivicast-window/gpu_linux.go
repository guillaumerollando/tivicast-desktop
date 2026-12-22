package main

import "os"

// Cartes NVIDIA (pilote propriétaire) : la vidéo des sites passée à l'affichage en DMA-BUF (images YUV partagées entre
// processus) sort en vert, figée ou saccadée, alors que le décodage est bon. Les images passent alors par une texture
// OpenGL ordinaire, comme le recommandent les distributions pour WebKitGTK avec ce pilote. Un réglage déjà posé par
// l'utilisateur est gardé. Fait avant le chargement de WebKit : ses processus héritent de l'environnement.
func init() {
	if _, err := os.Stat("/sys/module/nvidia"); err != nil {
		return
	}
	for _, k := range []string{"WEBKIT_GST_DMABUF_SINK_DISABLED", "WEBKIT_DISABLE_DMABUF_RENDERER"} {
		if _, set := os.LookupEnv(k); !set {
			_ = os.Setenv(k, "1")
		}
	}
}
